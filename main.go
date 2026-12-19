package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"strconv"
	"strings"
)

func init() { runtime.LockOSThread() }

func main() {
	if err := run(os.Args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			if h, ok := commandHelp[os.Args[1]]; ok {
				fmt.Println(h)
			} else {
				fmt.Println(usage)
			}
			return
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	switch {
	case len(args) > 0 && args[0] == "help":
		h, err := helpFor(args[1:])
		if err != nil {
			return err
		}
		fmt.Println(h)
		return nil
	case len(args) == 1 && args[0] == "--version":
		fmt.Println("ptoucher", appVersion())
		return nil
	case len(args) > 0 && args[0] == "version":
		return writeVersion(os.Stdout, args[1:])
	case len(args) == 2 && args[0] == "models" && (args[1] == "-h" || args[1] == "--help"):
		return flag.ErrHelp
	case len(args) == 1 && (args[0] == "--help" || args[0] == "-h"):
		return flag.ErrHelp
	case len(args) == 3 && args[0] == "internal-rfcomm" && !isUSB(args[1]):
		in := os.NewFile(3, "group input")
		if in == nil {
			return errors.New("missing private pipe")
		}
		defer in.Close()
		if info, err := in.Stat(); err != nil || info.Mode()&os.ModeNamedPipe == 0 {
			return errors.New("missing private pipe")
		}
		m, err := parseModel(args[2])
		if err != nil {
			return err
		}
		return bluetoothWorker(args[1], in, os.Stdout, m.withPrinter)
	case len(args) > 0 && args[0] == "mcp":
		return serveMCP(args[1:])
	case len(args) > 0 && args[0] == "discover":
		fs := flag.NewFlagSet("discover", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		usb := fs.Bool("usb", false, "")
		ble := fs.Bool("ble", false, "")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 0 || (*usb && *ble) {
			return fmt.Errorf("usage: ptoucher discover [--usb | --ble]")
		}
		if *usb {
			return discoverUSB()
		}
		return discover(*ble)
	case len(args) > 0 && args[0] == "tapes":
		return writeTapes(os.Stdout, args[1:])
	case len(args) == 1 && args[0] == "models":
		listModels()
		return nil
	case len(args) > 0 && args[0] == "status":
		return status(args[1:])
	case len(args) > 1 && args[0] == "preview":
		o, err := cliSelector().parsePrint(args, os.Stdin)
		if err != nil {
			return err
		}
		return preview(o)
	case len(args) > 0 && args[0] == "print":
		opts, err := cliSelector().parsePrint(args, os.Stdin)
		if err != nil {
			return err
		}
		return printLabels(opts)
	default:
		return errors.New(usage)
	}
}

type printOptions struct {
	tape tapeSpec
	settings
	addr                 string
	labels               []string
	copies               int
	halfCut, noFinalCut  bool
	cutBefore            []int
	dryRun               bool
	offlineOnly          bool
	allowUnverifiedMedia bool
}

func (sel selector) parsePrint(args []string, stdin io.Reader) (printOptions, error) {
	var o printOptions
	if len(args) == 0 || (args[0] != "print" && args[0] != "preview") {
		return o, errors.New(usage)
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	d := destinationFlags(fs)
	matchTape := fs.Bool("match-tape", false, "")
	for name, dst := range map[string]*tapeName{"media": &o.tape.Media, "background": &o.tape.Background, "text-color": &o.tape.TextColor} {
		fs.Func(name, "", func(v string) error {
			if v == "" || *dst != "" {
				return fmt.Errorf("specify --%s once with a value", name)
			}
			*dst = tapeName(v)
			return nil
		})
	}
	offline := fs.Bool("offline", false, "")
	fs.BoolVar(&o.allowUnverifiedMedia, "allow-unverified-media", false, "")
	count := fs.String("copies", "1", "")
	fs.BoolVar(&o.halfCut, "half-cut", false, "")
	fs.BoolVar(&o.noFinalCut, "no-final-cut", false, "")
	between := fs.Bool("cut-between-labels", false, "")
	fs.BoolVar(&o.dryRun, "dry-run", false, "")
	expand := o.flags(fs)
	if err := fs.Parse(args[1:]); err != nil {
		return o, err
	}

	var err error
	o.copies, err = strconv.Atoi(*count)
	if err != nil || o.copies < 1 || o.copies > 99 {
		return o, fmt.Errorf("--copies must be 1-99")
	}
	o.labels = fs.Args()
	// flag stops at the first operand. Do not silently print trailing options.
	literal := args[len(args)-len(o.labels)-1] == "--"
	if !literal {
		for _, label := range o.labels {
			if len(label) > 1 && strings.HasPrefix(label, "-") {
				return o, fmt.Errorf("put options before labels, or use -- before literal labels")
			}
		}
	}
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "model" {
			d.Model = o.model.String()
		}
	})
	planning := o.dryRun || args[0] == "preview"
	if *offline && !planning {
		return o, fmt.Errorf("--offline requires preview or --dry-run")
	}
	if err := o.tape.normalize(); err != nil {
		return o, err
	}
	if err := sel.configureTape(o.tape, millimeters(o.width), *matchTape, *offline); err != nil {
		return o, err
	}
	target := *d
	if *offline {
		target, err = d.normalize()
		o.offlineOnly = true
	} else if sel.inventory != nil {
		target, o.offlineOnly, err = sel.selectPrinter(target, planning)
	}
	if err != nil {
		return o, err
	}
	o.model, o.addr, err = target.resolve()
	if err != nil {
		return o, err
	}
	if o.width == 0 && !isNetwork(o.addr) {
		o.width = sel.detected
	}
	if err := o.check(fs, expand); err != nil {
		return o, err
	}
	if isNetwork(o.addr) && o.width == 0 {
		return o, fmt.Errorf("--network requires --width")
	}
	if err := o.checkProfile(); err != nil {
		return o, err
	}
	if args[0] == "print" {
		compressionSet := false
		fs.Visit(func(f *flag.Flag) {
			if f.Name == "compress" {
				compressionSet = true
			}
		})
		if !compressionSet {
			o.compress = !isUSB(o.addr) && !isNetwork(o.addr)
		}
	}
	// Count labels, not separators, against the command-wide page limit.
	inputs := o.labels
	o.labels = nil
	pending := false
	add := func(text string) error {
		n := len(o.labels)
		if !literal && !expand.active() && text == "::" {
			if n == 0 || pending {
				return fmt.Errorf(":: must separate nonempty groups")
			}
			pending = true
			return nil
		}
		if n >= 99/o.copies {
			return fmt.Errorf("job exceeds 99 pages")
		}
		if pending || (*between && n > 0 && text != o.labels[n-1]) {
			o.cutBefore = append(o.cutBefore, n)
		}
		pending = false
		o.labels = append(o.labels, text)
		return nil
	}
	if expand.active() {
		if len(inputs) != 1 {
			return o, fmt.Errorf("supply one template")
		}
		if err := expand.each(inputs[0], stdin, add); err != nil {
			return o, err
		}
	} else if len(inputs) == 0 && args[0] == "preview" {
		return o, fmt.Errorf("preview expects one label")
	} else if len(inputs) == 0 {
		scan := bufio.NewScanner(stdin)
		for scan.Scan() {
			if err := add(scan.Text()); err != nil {
				return o, err
			}
		}
		if err := scan.Err(); err != nil {
			return o, err
		}
	} else {
		for _, text := range inputs {
			if err := add(text); err != nil {
				return o, err
			}
		}
	}
	if o.special && len(o.cutBefore) > 0 {
		return o, fmt.Errorf("special tape cannot use full-cut groups")
	}
	if pending {
		return o, fmt.Errorf("expected a label after the :: separator")
	}
	if len(o.labels) == 0 {
		return o, fmt.Errorf("no labels supplied")
	}
	if interval := o.regularCutInterval(); interval > 0 && interval <= profiles[o.model].MaxInterval {
		o.cutEvery = interval
		o.cutBefore = nil
	}
	return o, nil
}
