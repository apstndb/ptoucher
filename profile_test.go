package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image/color"
	"math"
	"strings"
	"testing"
)

func TestProfileWireFormats(t *testing.T) {
	// Expected values taken from each command list and Appendix A.
	for _, tc := range []struct {
		name                            string
		pid                             uint16
		dpi                             int
		cmd                             byte
		notify, interval, half, offline bool
	}{
		{"PT-P910BT", 0x20c7, 360, 'G', true, true, true, false},
		{"PT-P900", 0x2083, 360, 'G', true, true, true, false},
		{"PT-P900W", 0x2085, 360, 'G', true, true, true, false},
		{"PT-P950NW", 0x2086, 360, 'G', true, true, true, false},
		{"PT-P710BT", 0x20af, 180, 'G', true, false, false, false},
		{"PT-P750W", 0x2062, 180, 'G', true, true, true, true},
		{"PT-E550W", 0x2060, 180, 'G', true, true, true, true},
		{"PT-P700", 0x2061, 180, 'g', false, false, false, false},
		{"PT-H500", 0x205e, 180, 'g', false, false, false, false},
		{"PT-E500", 0x205f, 180, 'g', false, false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o, err := parsePrint([]string{"print", "--usb", "--dry-run", "--model", tc.name, "--copies", "2", "--length", "25.4", "--margin", "0", "A"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			p := profiles[o.model]
			if p.PID != tc.pid || p.HalfCut != tc.half || (p.Transports.USB == offlineOnly) != tc.offline {
				t.Fatal(p)
			}
			jobs, err := prepareJobs(o)
			if err != nil || len(jobs) != 1 {
				t.Fatal(err)
			}
			j := jobs[0]
			prefix, rowSize := 202, 70
			if tc.dpi == 180 {
				prefix, rowSize = 102, 16
			}
			if len(j.ends) != 2 || j.raw != len(j.data) || !bytes.Equal(j.data[:prefix-2], make([]byte, prefix-2)) || string(j.data[prefix-2:prefix]) != "\x1b@" {
				t.Fatal("initialization")
			}
			start := prefix
			for i, end := range j.ends {
				page := j.data[start:end]
				start = int(end)
				header := page[:len(page)-tc.dpi*(3+rowSize)-1]
				z := bytes.Index(header, []byte("\x1biz"))
				flag := byte(i)
				if i == 1 && tc.dpi == 360 {
					flag = 2
				}
				if z < 0 || header[z+11] != flag || binary.LittleEndian.Uint32(header[z+7:]) != uint32(tc.dpi) || bytes.Contains(header, []byte("\x1bi!")) != tc.notify || bytes.Contains(header, []byte("\x1biA")) != tc.interval {
					t.Fatalf("header %x", header)
				}
				if page[len(page)-1] != []byte{12, 26}[i] {
					t.Fatal("terminator")
				}
				for off := len(header); off < len(page)-1; off += 3 + rowSize {
					if !bytes.Equal(page[off:off+3], []byte{tc.cmd, byte(rowSize), 0}) {
						t.Fatal("raster row", off)
					}
				}
			}
			o.compress = true
			compressed, err := prepareJobs(o)
			if err != nil || compressed[0].raw != len(j.data) || len(compressed[0].data) >= j.raw {
				t.Fatal("compressed size", err)
			}
		})
	}
}

func TestSmallHeadPins(t *testing.T) {
	for _, tc := range []struct {
		width          byte
		height, offset int
	}{{4, 24, 52}, {6, 32, 48}, {9, 50, 39}, {12, 70, 29}, {18, 112, 8}, {24, 128, 0}} {
		r, err := newRenderer(settings{model: p710, width: tc.width, qr: true})
		if err != nil || r.height != tc.height {
			t.Fatal(r.height, err)
		}
		im := white(2, r.height)
		im.Set(0, 0, color.Black)
		im.Set(0, r.height-1, color.Black)
		row := p710.encodeRows(im, p710.geometry()[tc.width].offset, false)
		for i := 0; i < 128; i++ {
			if (row[3+i/8]&(0x80>>uint(i%8)) != 0) != (i == tc.offset || i == tc.offset+tc.height-1) {
				t.Fatal(tc, i)
			}
		}
		packed := p710.encodeRows(im, tc.offset, true)
		if packed[len(packed)-1] != 'Z' || !bytes.Equal(unpackLine(t, packed[3:len(packed)-1], 16), row[3:19]) {
			t.Fatal(tc)
		}
	}
	seq := []byte("0123456789abcdef")
	if b := pack(seq); b[0] != 15 || !bytes.Equal(unpackLine(t, b, 16), seq) {
		t.Fatal(b)
	}
}

func TestProfileRestrictions(t *testing.T) {
	for _, a := range []string{"--model unknown", "--model P710BT --width 36", "--model P710BT --half-cut", "--model P710BT --cut-every 2", "--model P700 --half-cut", "--model E550W --cut-every 100", "--model P710BT --special-tape", "--model P700 --bluetooth 00:11:22:33:44:55"} {
		if _, err := parsePrint(strings.Fields("print --dry-run "+a+" A"), nil); err == nil {
			t.Fatal(a)
		}
	}
	for _, m := range []model{p750, e550} {
		o, err := parsePrint([]string{"print", "--model", m.String(), "--half-cut", "A", "B"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := runBatch(o, func(string, usePrinter) error { t.Fatal("opened offline printer"); return nil }); err == nil {
			t.Fatal(m)
		}
	}
	for m, code := range map[model]byte{p910: 'x', p900: 'q', p900w: 'o', p950: 'p', p700: 'g', h500: 'd', e500: 'e', p710: '?'} {
		// '?' is synthetic. Brother does not publish the P710BT code.
		b := make([]byte, 32)
		copy(b, "\x80\x20B0x0")
		b[4], b[10], b[11] = code, 9, 1
		for i := range profiles {
			if model(i).matches(b) != (model(i) == m) {
				t.Fatal(m, i)
			}
		}
		o := printOptions{settings: settings{model: m}}
		if err := o.selectMedia(b); err != nil {
			t.Fatal(err)
		}
		b[11] = 0x11
		if err := o.selectMedia(b); err == nil {
			t.Fatal("accepted tube")
		}
	}
}

func TestMCPProfiles(t *testing.T) {
	for i, p := range profiles {
		t.Run(p.Name, func(t *testing.T) {
			opened := false
			s := &printerMCP{connect: func(m model, addr string, use usePrinter) error {
				opened = true
				if int(m) != i || addr != "usb" {
					t.Fatalf("%s %s", m, addr)
				}
				f := make([]byte, 32)
				copy(f, "\x80\x20B0x0")
				f[4], f[10], f[11] = p.code, 9, 1
				if m == p710 {
					f[4] = '?'
				}
				return use(f, "", func(j printJob, more bool) ([]byte, error) {
					if j.model != m || more {
						return nil, fmt.Errorf("unexpected job")
					}
					f[18] = 1
					j.timings[0].confirmed = true
					return f, nil
				})
			}}
			input := batchInput{destination: destination{Model: p.Name, Transport: "usb"}, Labels: []labelInput{{Text: "A"}}, LengthMM: 25.4}
			_, plan, err := s.plan(t.Context(), input)
			if err != nil || plan.Model != p.Name || plan.OfflineOnly != (p.Transports.USB == offlineOnly) || plan.Experimental != (p.Transports.USB != verified) || math.Abs(plan.NominalMM-25.4) > 0.001 {
				t.Fatal(plan, err)
			}
			_, result, err := s.print(t.Context(), printRequest{plan.PlanID, true})
			if p.Transports.USB == offlineOnly {
				if plan.PlanID != "" || opened || err == nil {
					t.Fatal(plan, err)
				}
			} else if err != nil || result.Completed != 1 {
				t.Fatal(result, err)
			}
		})
	}
}

func TestProfileSessionGuard(t *testing.T) {
	for _, tc := range []struct {
		initial, completion byte
		wantWrites          int
	}{
		{'x', 'p', 0}, {'p', 'x', 1}, {'p', 'p', 2},
	} {
		writes := 0
		o, err := parsePrint(strings.Fields("print --model P950NW --half-cut A :: B C"), nil)
		if err != nil {
			t.Fatal(err)
		}
		err = runBatch(o, func(addr string, use usePrinter) error {
			b := make([]byte, 32)
			copy(b, "\x80\x20B0p0")
			b[4], b[10], b[11] = tc.initial, 9, 1
			return use(b, "", func(j printJob, more bool) ([]byte, error) {
				writes++
				b[4], b[18] = tc.completion, 1
				return b, nil
			})
		})
		if writes != tc.wantWrites || (err == nil) != (writes == 2) {
			t.Fatal(tc, writes, err)
		}
	}
	for _, d := range []destination{{Model: "PT-P950NW", Transport: "bluetooth"}, {Model: "PT-P700", Address: "00:11:22:33:44:55"}, {Model: "invalid"}} {
		if _, _, err := d.resolve(); err == nil {
			t.Fatal(d)
		}
	}
	d := destination{Model: "p950nw", Transport: "bluetooth", Address: "00:11:22:33:44:55"}
	if m, addr, err := d.resolve(); err != nil || addr != d.Address || m != p950 {
		t.Fatal(m, addr, err)
	}
}
