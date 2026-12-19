package main

import (
	"errors"
	"strings"
	"testing"
)

func TestSelectionPolicies(t *testing.T) {
	usb := candidate{p910, "usb:000ABCDE1234"}
	bt := candidate{p910, "00:11:22:33:44:55"}
	lan := networkPrinters{"tcp://192.0.2.4": p950}
	var calls []string
	s := selector{network: lan, inventory: func(transport string) ([]candidate, error) {
		calls = append(calls, transport)
		return []candidate{bt, usb}, nil
	}, probe: func(candidate) (printerStatus, error) { return printerStatus{Serial: "XXXXX1234"}, nil }}
	for _, args := range []string{"", "--select auto"} {
		calls = nil
		if _, addr, err := s.parseStatus(strings.Fields(args)); err != nil || addr != usb.addr || strings.Join(calls, ",") != "usb" {
			t.Fatal(args, addr, calls, err)
		}
	}
	for _, args := range []string{"--select unique", "--select first", "--select=", "--select auto --select unique"} {
		if _, _, err := s.parseStatus(strings.Fields(args)); err == nil {
			t.Fatal(args)
		}
	}
	for _, verb := range []string{"print", "preview"} {
		if _, err := s.parsePrint([]string{verb, "--select", "unique", "A"}, nil); err == nil || !strings.Contains(err.Error(), "multiple printers") {
			t.Fatal(verb, err)
		}
	}
	s.inventory = fixture(bt, usb, candidate{p910, "usb:000XXXXX1234"})
	if _, _, err := s.parseStatus(nil); err == nil {
		t.Fatal("ambiguous USB")
	}
	if _, addr, err := s.parseStatus([]string{"--bluetooth", "auto"}); err != nil || addr != bt.addr {
		t.Fatal(addr, err)
	}
	s.inventory = fixture(bt)
	if _, addr, err := s.parseStatus(nil); err != nil || addr != bt.addr {
		t.Fatal(addr, err)
	}
	s.inventory = fixture()
	if _, addr, err := s.parseStatus(nil); err != nil || addr != "tcp://192.0.2.4" {
		t.Fatal(addr, err)
	}
	if _, _, err := s.parseStatus([]string{"--usb"}); err == nil {
		t.Fatal("explicit USB fell through")
	}
}

func TestSelectionTapePriority(t *testing.T) {
	usb := candidate{p910, "usb:A"}
	bt := candidate{p910, "00:11:22:33:44:55"}
	for _, tc := range []struct {
		width float64
		fail  bool
		want  string
		calls int
	}{
		{12, false, usb.addr, 1}, {9, false, bt.addr, 2}, {12, true, "", 1},
	} {
		calls := 0
		s := selector{inventory: fixture(bt, usb), width: 12, probe: func(c candidate) (printerStatus, error) {
			calls++
			if c == usb {
				if tc.fail {
					return printerStatus{}, errPrinterBusy
				}
				return printerStatus{Idle: true, WidthMM: tc.width}, nil
			}
			return printerStatus{Idle: true, WidthMM: 12}, nil
		}}
		d, _, err := s.selectPrinter(destination{}, false)
		if tc.fail && !errors.Is(err, errPrinterBusy) || !tc.fail && err != nil || calls != tc.calls {
			t.Fatal(tc, err, calls)
		}
		if !tc.fail {
			_, addr, err := d.resolve()
			if err != nil || addr != tc.want {
				t.Fatal(tc, addr, err)
			}
		}
	}
}

func TestMCPSelectionPolicies(t *testing.T) {
	usb := candidate{p910, "usb:A"}
	bt := candidate{p910, "00:11:22:33:44:55"}
	s := printerMCP{inventory: fixture(bt, usb), connect: func(m model, addr string, use usePrinter) error {
		if addr != usb.addr {
			t.Fatal(addr)
		}
		f := make([]byte, 32)
		copy(f, "\x80\x20B0x0")
		f[10] = 12
		f[11] = 1
		return use(f, "", nil)
	}}
	for _, mode := range []string{"", "auto", "unique", "first"} {
		d := destination{Select: mode}
		_, st, err := s.status(t.Context(), d)
		_, plan, planErr := s.plan(t.Context(), batchInput{destination: d, Labels: []labelInput{{Text: "A"}}})
		if mode == "" || mode == "auto" {
			if err != nil || planErr != nil || st.Transport != "usb" || plan.USBSerial != "A" {
				t.Fatal(mode, err, planErr)
			}
		} else if err == nil || planErr == nil {
			t.Fatal(mode, err, planErr)
		}
	}
}
