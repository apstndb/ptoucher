package main

import (
	"errors"
	"io"
	"strings"
	"testing"
)

// Encoding tests use offline defaults without inspecting the host.
func parsePrint(args []string, stdin io.Reader) (printOptions, error) {
	return (selector{}).parsePrint(args, stdin)
}

func fixture(devices ...candidate) inventoryFunc {
	return func(string) ([]candidate, error) { return devices, nil }
}
func parseStatus(args []string) (model, string, error) {
	return (selector{inventory: fixture(candidate{p910, "usb:001Ab"}, candidate{p910, "00:11:22:33:44:55"})}).parseStatus(args)
}

func TestUSBPreference(t *testing.T) {
	s := selector{inventory: fixture(candidate{p910, "usb:000ABCDE1234"}, candidate{p910, "00:11:22:33:44:55"})}
	s.probe = matchingSerial
	m, addr, err := s.parseStatus([]string{"--select", "unique"})
	if err != nil || m != p910 || addr != "usb:000ABCDE1234" {
		t.Fatal(m, addr, err)
	}
}

func matchingSerial(candidate) (printerStatus, error) {
	return printerStatus{Idle: true, Serial: "ABCDE1234"}, nil
}
func TestAutomaticSelection(t *testing.T) {
	a := candidate{p910, "usb:000ABCDE1234"}
	b := candidate{p910, "00:11:22:33:44:55"}
	c := candidate{p710, "usb:00X"}
	d := candidate{p950, "00:11:22:33:44:aa"}
	s := selector{inventory: fixture(a, b, c, d), probe: matchingSerial}
	for args, want := range map[string]candidate{
		"--model PT-P910BT": a, "--usb-serial 00X": c, "--address 00-11-22-33-44-AA": d, "--bluetooth 00:11:22:33:44:55": b, "--model PT-P950NW --bluetooth auto": d,
	} {
		m, addr, err := s.parseStatus(strings.Fields(args))
		if err != nil || m != want.m || addr != want.addr {
			t.Fatal(args, m, addr, err)
		}
	}
	for _, args := range []string{"", "--usb", "--bluetooth auto", "--model PT-P910BT --usb-serial 00X", "--usb --address 192.0.2.1", "--network auto", "--usb-serial unknown"} {
		if _, _, err := s.parseStatus(strings.Fields(args)); err == nil {
			t.Fatal(args)
		}
	}
	for _, set := range [][]candidate{{a, b, {p910, "usb:B1234"}}, {a, b, {p910, d.addr}}, {a, {p910, b.addr}}, {d, {p950, a.addr}}} {
		if _, _, err := (selector{inventory: fixture(set...)}).parseStatus([]string{"--select", "unique"}); err == nil {
			t.Fatal(set)
		}
	}
}
func TestIPSelection(t *testing.T) {
	const ip = "192.0.2.10"
	s := selector{inventory: fixture(), network: networkPrinters{networkPrefix + ip: p950}}
	for _, d := range []destination{{Address: ip}, {Model: p950.String()}, {Transport: "network"}} {
		got, offline, err := s.selectPrinter(d, true)
		if err != nil || offline || got.Model != p950.String() || got.Address != ip {
			t.Fatal(got, err)
		}
	}
	s.network = nil
	s.detectIP = func(address string) (model, error) {
		if address != ip {
			t.Fatal(address)
		}
		return p950, nil
	}
	m, addr, err := s.parseStatus([]string{"--address", ip})
	if err != nil || m != p950 || addr != networkPrefix+ip {
		t.Fatal(m, addr, err)
	}
	if _, _, err := s.selectPrinter(destination{Address: ip}, true); err == nil {
		t.Fatal("unrequested SNMP")
	}
}
func TestMatchTapeByWidth(t *testing.T) {
	a := candidate{p910, "usb:000ABCDE1234"}
	b := candidate{p910, "usb:B"}
	s := selector{inventory: fixture(a, b, candidate{p910, "00:11:22:33:44:55"})}
	calls := 0
	s.probe = func(c candidate) (printerStatus, error) {
		if !isUSB(c.addr) {
			return matchingSerial(c)
		}
		calls++
		if c == a {
			return printerStatus{Idle: true, WidthMM: 36}, nil
		}
		if c != b {
			t.Fatal(c)
		}
		return printerStatus{Idle: true, WidthMM: 9}, nil
	}
	parse := func(flags string) (printOptions, error) {
		return s.parsePrint(strings.Fields("print --dry-run "+flags+" A"), nil)
	}
	for _, flags := range []string{"--width 36", "--match-tape", "--offline --match-tape --width 9"} {
		if _, err := parse(flags); err == nil || calls != 0 {
			t.Fatal(flags, calls, err)
		}
	}
	o, err := parse("--width 36 --match-tape")
	if err != nil || calls != 2 || o.addr != a.addr || o.width != 36 {
		t.Fatal(o, calls, err)
	}
	if _, err := parse("--width 12 --match-tape"); err == nil {
		t.Fatal("no match")
	}
	for _, mode := range []string{"multiple", "busy", "unreadable", "unknown"} {
		s.probe = func(c candidate) (printerStatus, error) {
			if c == b && mode == "unknown" {
				return printerStatus{Idle: true}, nil
			}
			if c == b && mode == "unreadable" {
				return printerStatus{}, errors.New("status failed")
			}
			return printerStatus{Idle: c == a || mode != "busy", WidthMM: 36}, nil
		}
		if _, err := parse("--width 36 --match-tape"); err == nil {
			t.Fatal(mode)
		}
	}
}
func TestMCPWidthPin(t *testing.T) {
	a, b := candidate{p910, "usb:A"}, candidate{p910, "usb:B"}
	var calls []string
	s := printerMCP{inventory: fixture(a, b), connect: func(m model, addr string, use usePrinter) error {
		calls = append(calls, addr)
		f := make([]byte, 32)
		copy(f, "\x80\x20B0x0")
		f[10], f[11] = 9, 1
		if addr == b.addr && len(calls) <= 2 {
			f[10] = 36
		}
		return use(f, "", func(printJob, bool) ([]byte, error) { t.Fatal("sent after cassette swap"); return nil, nil })
	}}
	for _, in := range []batchInput{
		{MatchTape: true}, {MatchTape: true, Offline: true, WidthMM: 9},
		{MatchTape: true, WidthMM: 9, destination: destination{Model: p950.String(), Address: "192.0.2.10"}},
	} {
		if _, err := s.options(t.Context(), in); err == nil || len(calls) != 0 {
			t.Fatal(in, err)
		}
	}
	in := batchInput{MatchTape: true, WidthMM: 36, Labels: []labelInput{{Text: "A"}}}
	_, plan, err := s.plan(t.Context(), in)
	if err != nil || plan.USBSerial != "B" || plan.PlanID == "" {
		t.Fatal(plan, err)
	}
	s.inventory = fixture(a)
	_, _, err = s.print(t.Context(), printRequest{plan.PlanID, true})
	if err == nil || !strings.Contains(err.Error(), "width") || len(calls) != 3 || calls[2] != b.addr {
		t.Fatal(calls, err)
	}
}
