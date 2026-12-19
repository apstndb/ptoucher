package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"
)

func (sel selector) parseStatus(args []string) (model, string, error) {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	d := destinationFlags(fs)
	fs.Func("model", "", func(v string) error {
		if v == "" {
			return fmt.Errorf("empty model")
		}
		d.Model = v
		return nil
	})
	if err := fs.Parse(args); err != nil {
		return 0, "", err
	}
	if fs.NArg() != 0 {
		return 0, "", fmt.Errorf("usage: ptoucher status [--select auto|unique] [--model MODEL] [--usb | --usb-serial SERIAL | --bluetooth ADDRESS|auto | --address MAC|IP | --network IP]")
	}
	target, _, err := sel.selectPrinter(*d, false)
	if err != nil {
		return 0, "", err
	}
	return target.resolve()
}

func status(args []string) error {
	m, addr, err := cliSelector().parseStatus(args)
	if err != nil {
		return err
	}
	show := func(reply []byte, serial string, _ sendGroup) error {
		line, err := m.decodeStatus(reply)
		if err == nil {
			if serial != "" {
				line += " serial=" + serial
			}
			fmt.Println(line, "via", candidate{m: m, addr: addr}.transport(), addr)
		}
		return err
	}
	if isNetwork(addr) {
		return networkStatus(context.Background(), m, addr, show)
	}
	return m.withPrinter(addr, show)
}

// Brother Raster Command Reference 1.02, section 4, ESC i S.
func decodeStatus(b []byte) (string, error) { return p910.decodeStatus(b) }

func (m model) matches(b []byte) bool {
	if len(b) != 32 || string(b[:4]) != "\x80\x20B0" || b[5] != '0' {
		return false
	}
	// See DESIGN.md. The P900W table gives conflicting text and hex.
	if m == p900w && b[4] == 0x69 {
		return true
	}
	if m == p710 {
		// Brother omits this code. Only accept an otherwise unassigned printable
		// code behind the exact USB PID. The USB reader pins it for the session.
		if b[4] < 0x21 || b[4] > 0x7e || b[4] == 0x69 {
			return false
		}
		for _, p := range profiles {
			if p.code == b[4] {
				return false
			}
		}
		return true
	}
	return b[4] == profiles[m].code
}

func (m model) decodeStatus(b []byte) (string, error) {
	if !m.matches(b) {
		return "", fmt.Errorf("invalid %s status: % x", m, b)
	}
	if b[18] != 0 && b[18] != 2 {
		return "", fmt.Errorf("unexpected status type %#02x", b[18])
	}
	battery := "unknown"
	if m == p910 {
		battery = label(b[6], map[byte]string{0x20: "full", 0x22: "half", 0x23: "low", 0x24: "recharge", 0x30: "full+AC", 0x32: "half+AC", 0x33: "low+AC", 0x34: "recharge+AC", 0x37: "absent"})
	} else if profiles[m].DPI == 360 {
		battery = label(b[6], map[byte]string{0: "full", 1: "half", 2: "low", 3: "recharge", 4: "AC", 255: "unknown"})
	}
	return fmt.Sprintf("%s tape=%s media=%s background=%s text=%s battery=%s errors=%02x/%02x extended=%02x status=%02x",
		m, widthName(b[10]), label(b[11], mediaNames), label(b[24], tapeColors),
		label(b[25], textColors),
		battery,
		b[8], b[9], b[7], b[18]) + details(b), nil
}

func label(code byte, names map[byte]string) string {
	if name, ok := names[code]; ok {
		return name
	}
	return fmt.Sprintf("0x%02x", code)
}

func widthName(w byte) string {
	switch w {
	case 0:
		return "none"
	case 4:
		return "3.5mm"
	}
	return fmt.Sprintf("%dmm", w)
}

var mediaNames = map[byte]string{0: "none", 1: "laminated", 3: "non-laminated", 4: "fabric", 0x14: "flexible-ID", 0x15: "satin", 255: "incompatible"}
var textColors = map[byte]string{1: "white", 2: "other", 4: "red", 5: "blue", 8: "black", 10: "gold", 0x62: "blue-F", 0xf0: "cleaning", 0xf1: "stencil", 255: "incompatible"}
var tapeColors = map[byte]string{
	1: "white", 2: "other", 3: "clear", 4: "red", 5: "blue", 6: "yellow", 7: "green", 8: "black", 9: "clear-white-text",
	0x20: "matte-white", 0x21: "matte-clear", 0x22: "matte-silver", 0x23: "satin-gold", 0x24: "satin-silver",
	0x30: "blue-D", 0x31: "red-D", 0x40: "fluorescent-orange", 0x41: "fluorescent-yellow",
	0x50: "berry-pink-S", 0x51: "light-gray-S", 0x52: "lime-green-S", 0x60: "yellow-F", 0x61: "pink-F", 0x62: "blue-F",
	0x70: "white-HS", 0x90: "white-flex", 0x91: "yellow-flex", 0xf0: "cleaning", 0xf1: "stencil", 255: "incompatible",
}

func details(b []byte) string {
	var names []string
	for i, group := range [][]string{{"no-media", "end-of-media", "cutter-jam", "weak-battery", "in-use", "unknown-20", "high-voltage", "unknown-80"}, {"wrong-media", "expansion-buffer-full", "communication", "communication-buffer-full", "cover-open", "overheating", "black-mark", "system"}} {
		for bit, name := range group {
			if b[8+i]&(1<<bit) != 0 {
				names = append(names, name)
			}
		}
	}
	if b[7] != 0 {
		names = append(names, label(b[7], map[byte]string{0x21: "incompatible-media"}))
	}
	if b[18] == 5 {
		names = append(names, label(b[22], map[byte]string{0: "unavailable", 1: "cover-open", 2: "cover-closed", 3: "cooling-started", 4: "cooling-finished"}))
	}
	if b[19] != 0 || b[20] != 0 || b[21] != 0 || b[18] == 6 {
		names = append(names, fmt.Sprintf("phase=%s/%d", label(b[19], map[byte]string{0: "receiving", 1: "printing"}), int(b[20])*256+int(b[21])))
	}
	if len(names) == 0 {
		return ""
	}
	return " " + strings.Join(names, ",")
}

func idleStatus(b []byte) bool { return len(b) == 32 && b[7]|b[8]|b[9]|b[18]|b[19]|b[20]|b[21] == 0 }

func (o *printOptions) selectMedia(b []byte) error {
	line, err := o.model.decodeStatus(b)
	if err != nil {
		return err
	}
	if !idleStatus(b) {
		return fmt.Errorf("not ready: %s", line)
	}
	if _, ok := o.model.geometry()[b[10]]; !ok || o.width != 0 && o.width != b[10] {
		return fmt.Errorf("unsupported or unexpected tape width: %s", line)
	}
	if profiles[o.model].DPI == 180 && b[11] != 1 && b[11] != 3 {
		return fmt.Errorf("unsupported tape: %s", line)
	}
	switch b[11] {
	case 1, 3, 0x14:
	case 4, 0x15:
		if !o.special {
			return fmt.Errorf("use --special-tape for %s", line)
		}
	default:
		return fmt.Errorf("unsupported tape: %s", line)
	}
	if b[24] == 0xf0 || b[24] == 0xff {
		return fmt.Errorf("unprintable tape: %s", line)
	}
	if err := o.tape.check(b); err != nil {
		return err
	}
	o.width, o.media = b[10], b[11]
	return nil
}
