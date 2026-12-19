package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func unpack(t *testing.T, b []byte) []byte { return unpackLine(t, b, 70) }
func unpackLine(t *testing.T, b []byte, size int) []byte {
	t.Helper()
	var out []byte
	for len(b) > 0 {
		n := int(int8(b[0]))
		b = b[1:]
		if n >= 0 {
			out = append(out, b[:n+1]...)
			b = b[n+1:]
		} else if n != -128 {
			out = append(out, bytes.Repeat(b[:1], 1-n)...)
			b = b[1:]
		}
	}
	if len(out) != size {
		t.Fatal("invalid decoded line length", len(out))
	}
	return out
}

func TestRasterFormats(t *testing.T) {
	seq := make([]byte, 70)
	for i := range seq {
		seq[i] = byte(i)
	}
	for _, line := range [][]byte{seq, make([]byte, 70), bytes.Repeat([]byte{1, 2, 2, 2, 3}, 14)} {
		if !bytes.Equal(unpack(t, pack(line)), line) {
			t.Fatal("packbits round trip")
		}
	}
	for _, tt := range []struct {
		w         byte
		h, offset int
	}{{4, 48, 264}, {6, 64, 256}, {9, 106, 235}, {12, 150, 213}, {18, 234, 171}, {24, 320, 128}, {36, 454, 61}} {
		o := printOptions{labels: []string{"箱A"}, copies: 2, halfCut: true, settings: settings{width: tt.w, compress: true, mirror: true, margin: "1.5mm", cutEvery: 2}}
		j, err := buildJob(o)
		if err != nil {
			t.Fatal(err)
		}
		p := j.data[202:j.ends[0]]
		if p[13] != tt.w || p[24] != 192 || p[28] != 2 || p[32] != 12 || binary.LittleEndian.Uint16(p[36:]) != 21 || p[39] != 2 || len(j.data) >= j.raw {
			t.Fatal("invalid header", p[:40])
		}
		r, err := newRenderer(o.settings)
		if err != nil {
			t.Fatal(err)
		}
		im, err := r.render("箱A")
		if err != nil || im.Rect.Dy() != tt.h {
			t.Fatal(err)
		}
		b := p[40 : len(p)-1]
		blank := false
		for x := 0; x < im.Rect.Dx(); x++ {
			var line []byte
			switch b[0] {
			case 'Z':
				line = make([]byte, 70)
				b = b[1:]
				blank = true
			case 'G':
				k := int(binary.LittleEndian.Uint16(b[1:]))
				line = unpack(t, b[3:3+k])
				b = b[3+k:]
			default:
				t.Fatal("invalid raster opcode")
			}
			for pin := 0; pin < 560; pin++ {
				y := pin - tt.offset
				if (line[pin/8]&(128>>(pin%8)) != 0) != (y >= 0 && y < tt.h && im.GrayAt(x, y).Y == 0) {
					t.Fatal(tt, x, y)
				}
			}
		}
		if !blank || len(b) != 0 {
			t.Fatal("invalid raster stream")
		}
	}
}

func TestMediaAndErrors(t *testing.T) {
	b := make([]byte, 32)
	copy(b, "\x80\x20B0x0")
	b[10], b[24], b[25] = 12, 0x22, 0x62
	for _, m := range []byte{1, 3, 4, 0x14, 0x15, 0x11, 0, 255} {
		b[11] = m
		o := printOptions{}
		err := o.selectMedia(b)
		if (err == nil) != (m == 1 || m == 3 || m == 0x14) {
			t.Fatal(m, err)
		}
		if m == 4 || m == 0x15 {
			o.special = true
			if err := o.selectMedia(b); err != nil {
				t.Fatal(err)
			}
			o.labels = []string{"ABC"}
			o.copies = 1
			j, err := buildJob(o)
			if err != nil || j.data[226] != 0 || j.data[230] != 0 || j.data[234] != 24 || j.media != m || j.width != 12 {
				t.Fatal("special tape", m, err)
			}
		}
	}
	b[11] = 1
	o := printOptions{settings: settings{width: 9}}
	if o.selectMedia(b) == nil {
		t.Fatal("unexpected width")
	}
	b[7], b[8], b[9] = 0x21, 12, 0x24
	line, err := decodeStatus(b)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"matte-silver", "blue-F", "incompatible-media", "weak-battery", "cutter-jam", "overheating", "communication"} {
		if !strings.Contains(line, s) {
			t.Fatal(line)
		}
	}
	b[18], b[22] = 5, 3
	if !strings.Contains(details(b), "cooling-started") {
		t.Fatal(details(b))
	}
}

func TestExpansion(t *testing.T) {
	for _, tc := range []struct {
		args, input string
		want        []string
	}{
		{"print --csv - {name}", "name\n::\nUSB\n", []string{"::", "USB"}},
		{"print --serial-start 5 --serial-step -2 --serial-count 3 A{n}", "", []string{"A5", "A3", "A1"}},
	} {
		o, err := parsePrint(strings.Fields(tc.args), strings.NewReader(tc.input))
		if err != nil || !slices.Equal(o.labels, tc.want) || len(o.cutBefore) != 0 {
			t.Fatal(o, err)
		}
	}
	for _, args := range []string{"--width 4 X", "--width 7 X", "--margin NaN X", "--length 1mm X", "--cut-every 256 X", "--special-tape --half-cut A", "--special-tape A :: B", "--image --qr X", "--serial-count 3 X", "--serial-count 0 {n}", "--csv - {missing}", "--rotate 42 X", "--copies 2 --serial-count 50 {n}"} {
		if _, err := parsePrint(strings.Fields("print "+args), strings.NewReader("name\na\n")); err == nil {
			t.Fatal(args)
		}
	}
}

func TestRenderOptions(t *testing.T) {
	for _, tc := range []struct {
		o settings
		s string
	}{
		{settings{}, strings.Repeat("A", 25)},
		{settings{frame: true, invert: true}, "電源\nUSB"},
		{settings{vertical: true}, "電源\nケーブル"},
		{settings{rotate: 90}, "ABC"},
		{settings{size: 40, length: "50mm"}, "日本語"},
		{settings{qr: true}, "日本語"},
		{settings{barcode: true}, "ABC123"},
	} {
		r, err := newRenderer(tc.o)
		if err != nil {
			t.Fatal(err)
		}
		im, err := r.render(tc.s)
		if err != nil {
			t.Fatal(tc.s, err)
		}
		if im.Rect.Dy() != 106 || !bytes.Contains(im.Pix, []byte{0}) || !bytes.Contains(im.Pix, []byte{255}) {
			t.Fatal(tc.s)
		}
		if tc.o.length != "" && im.Rect.Dx() != 623 {
			t.Fatal(im.Rect)
		}
		if tc.o.vertical && im.Rect.Dx() <= 106 {
			t.Fatal("vertical text should extend along tape")
		}
	}
	r, _ := newRenderer(settings{length: "10mm"})
	if _, err := r.render("long"); err == nil {
		t.Fatal("clipped text")
	}
}

func TestImageInputs(t *testing.T) {
	for _, ext := range []string{"png", "jpg", "svg"} {
		t.Run(ext, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "sample."+ext)
			var b bytes.Buffer
			im := white(4, 2)
			im.Set(0, 0, color.Black)
			im.Set(1, 1, color.Gray{128})
			switch ext {
			case "png":
				if err := png.Encode(&b, im); err != nil {
					t.Fatal(err)
				}
			case "jpg":
				if err := jpeg.Encode(&b, im, nil); err != nil {
					t.Fatal(err)
				}
			case "svg":
				if _, err := exec.LookPath("rsvg-convert"); err != nil {
					t.Skip(err)
				}
				b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" width="4" height="2"><rect width="1" height="1"/></svg>`)
			}
			if err := os.WriteFile(path, b.Bytes(), 0600); err != nil {
				t.Fatal(err)
			}
			r, _ := newRenderer(settings{image: true, dither: true})
			out, err := r.render(path)
			if err != nil {
				t.Fatal(err)
			}
			if out.Rect != image.Rect(0, 0, 212, 106) || out.GrayAt(200, 100).Y != 255 {
				t.Fatal(out.Rect)
			}
		})
	}
}
