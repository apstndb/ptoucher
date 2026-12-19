package main

import (
	"encoding/csv"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
)

type band struct{ height, offset int }

// Wire width 4 represents 3.5 mm. Raster pins begin on the right margin.
var bands = map[byte]band{4: {48, 264}, 6: {64, 256}, 9: {106, 235}, 12: {150, 213}, 18: {234, 171}, 24: {320, 128}, 36: {454, 61}}

type settings struct {
	model                     model
	width, media              byte
	margin, length            string
	cutEvery                  int
	mirror, compress, special bool

	fontPath                        string
	rotate, size                    int
	vertical, frame, invert, dither bool
	image, qr, barcode, inlineImage bool
}

type expansion struct {
	file               string
	count, start, step int
}

func (e expansion) active() bool { return e.count != 0 || e.file != "" }

func (o *settings) flags(f *flag.FlagSet) *expansion {
	f.Func("model", "", func(v string) error {
		if v == "" {
			return fmt.Errorf("empty model")
		}
		m, err := parseModel(v)
		o.model = m
		return err
	})
	f.Func("width", "", func(v string) error {
		v = strings.TrimSuffix(v, "mm")
		if v == "3.5" {
			o.width = 4
			return nil
		}
		for w := range bands {
			if w != 4 && v == strconv.Itoa(int(w)) {
				o.width = w
				return nil
			}
		}
		return fmt.Errorf("unsupported width")
	})
	f.StringVar(&o.margin, "margin", "", "")
	f.StringVar(&o.length, "length", "", "")
	f.IntVar(&o.cutEvery, "cut-every", 0, "")
	f.IntVar(&o.rotate, "rotate", 0, "")
	f.StringVar(&o.fontPath, "font", "", "")
	f.IntVar(&o.size, "font-size", 0, "")
	for name, p := range map[string]*bool{
		"compress": &o.compress, "mirror": &o.mirror, "special-tape": &o.special,
		"vertical": &o.vertical, "frame": &o.frame, "invert": &o.invert, "dither": &o.dither,
		"image": &o.image, "qr": &o.qr, "barcode": &o.barcode,
	} {
		f.BoolVar(p, name, false, "")
	}
	e := &expansion{}
	f.StringVar(&e.file, "csv", "", "")
	f.IntVar(&e.count, "serial-count", 0, "")
	f.IntVar(&e.start, "serial-start", 1, "")
	f.IntVar(&e.step, "serial-step", 1, "")
	return e
}

func (o printOptions) check(f *flag.FlagSet, e *expansion) error {
	seen := map[string]bool{}
	f.Visit(func(x *flag.Flag) { seen[x.Name] = true })
	if seen["serial-count"] || seen["serial-start"] || seen["serial-step"] {
		if e.count < 1 || e.count > 99 || seen["csv"] {
			return fmt.Errorf("use --serial-count 1-99 separately from --csv")
		}
	}
	for _, name := range []string{"font", "csv", "length", "margin"} {
		if seen[name] && f.Lookup(name).Value.String() == "" {
			return fmt.Errorf("empty --%s", name)
		}
	}
	if seen["cut-every"] && (o.cutEvery < 1 || o.cutEvery > 255) {
		return fmt.Errorf("--cut-every must be 1-255")
	}
	if o.special && (o.halfCut || o.cutEvery != 0) {
		return fmt.Errorf("special tape cannot request cuts")
	}
	if o.rotate < 0 || o.rotate > 270 || o.rotate%90 != 0 {
		return fmt.Errorf("invalid rotation")
	}
	if seen["font-size"] && (o.size < 1 || o.size > maxDots) {
		return fmt.Errorf("invalid font size")
	}
	if o.image && o.qr || o.image && o.barcode || o.barcode && o.qr {
		return fmt.Errorf("choose one input format")
	}
	if (o.image || o.qr || o.barcode) && (o.vertical || o.fontPath != "" || o.size != 0) {
		return fmt.Errorf("font and vertical options require text")
	}
	_, _, err := o.dimensions()
	return err
}

const maxDots = 14173 // CLI memory budget of approximately one metre per page.
func (o settings) dots(s string) (int, error) {
	v, err := strconv.ParseFloat(strings.TrimSuffix(s, "mm"), 64)
	if err != nil || !(v >= 0 && v <= 1000) {
		return 0, fmt.Errorf("invalid millimetres %q", s)
	}
	dots := int(math.Round(v * float64(profiles[o.model].DPI) / 25.4))
	if v > 0 && dots == 0 {
		return 0, fmt.Errorf("dimension rounds to zero dots")
	}
	return dots, nil
}

func (o settings) dotLimit() int {
	return int(math.Round(1000 * float64(profiles[o.model].DPI) / 25.4))
}

func (o settings) dimensions() (int, int, error) {
	m, w := 43, 0
	if profiles[o.model].DPI == 180 {
		m = 21
	}
	var err error
	if o.margin != "" {
		m, err = o.dots(o.margin)
		if err != nil {
			return 0, 0, err
		}
	}
	if 2*m >= o.dotLimit() {
		return 0, 0, fmt.Errorf("margins too large")
	}
	if o.length != "" {
		w, err = o.dots(o.length)
		if err != nil {
			return 0, 0, err
		}
		if w == 0 {
			return m, 0, nil
		}
		w -= 2 * m
		if w <= 0 {
			return 0, 0, fmt.Errorf("length must exceed both margins")
		}
	}
	return m, w, nil
}

var field = regexp.MustCompile(`\{([^{}]+)\}`)

func (e expansion) each(t string, stdin io.Reader, add func(string) error) error {
	if e.count > 0 {
		if !strings.Contains(t, "{n}") {
			return fmt.Errorf("serial template needs {n}")
		}
		n := e.start
		for i := 0; i < e.count; i++ {
			if err := add(strings.ReplaceAll(t, "{n}", strconv.Itoa(n))); err != nil {
				return err
			}
			next := n + e.step
			if i+1 < e.count && (e.step > 0 && next < n || e.step < 0 && next > n) {
				return fmt.Errorf("serial overflow")
			}
			n = next
		}
		return nil
	}
	if e.file != "-" {
		f, err := os.Open(e.file)
		if err != nil {
			return err
		}
		defer f.Close()
		stdin = f
	}
	r := csv.NewReader(stdin)
	names, err := r.Read()
	if err != nil {
		return fmt.Errorf("CSV header: %w", err)
	}
	names[0] = strings.TrimPrefix(names[0], "\ufeff")
	cols := map[string]int{}
	for i, name := range names {
		k := "{" + name + "}"
		if _, ok := cols[k]; ok || name == "" {
			return fmt.Errorf("invalid CSV column %q", name)
		}
		cols[k] = i
	}
	keys := field.FindAllString(t, -1)
	if len(keys) == 0 {
		return fmt.Errorf("CSV template needs {column}")
	}
	for _, k := range keys {
		if _, ok := cols[k]; !ok {
			return fmt.Errorf("unknown CSV column %s", k)
		}
	}
	for {
		row, err := r.Read()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if err := add(field.ReplaceAllStringFunc(t, func(k string) string { return row[cols[k]] })); err != nil {
			return err
		}
	}
}
