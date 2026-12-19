package main

import (
	"errors"
	"strings"
	"testing"
)

func TestUSBSelection(t *testing.T) {
	for _, tc := range []struct {
		serials []string
		want    string
		index   int
	}{
		{nil, "", -1},
		{[]string{""}, "", 0},
		{[]string{"ABC"}, "", 0},
		{[]string{"ABC", ""}, "", -1},
		{[]string{"ABC", "abc"}, "abc", 1},
		{[]string{"", "007", "008"}, "007", 1},
		{[]string{"ABC", "ABC"}, "ABC", -1},
		{[]string{"ABC"}, "abc", -1},
		{[]string{"ABC"}, "AB", -1},
		{[]string{""}, "ABC", -1},
	} {
		s := usbSelection{want: tc.want}
		index := -1
		for i, serial := range tc.serials {
			if s.consider(serial) {
				index = i
			}
		}
		if err := s.check(p910); err != nil {
			index = -1
		}
		if index != tc.index {
			t.Fatalf("%q serial %q got %d want %d", tc.serials, tc.want, index, tc.index)
		}
	}
}

func TestUSBSerialCLI(t *testing.T) {
	for _, flags := range []string{"--usb-serial 001Ab", "--usb --usb-serial 001Ab", "--usb-serial 001Ab --usb"} {
		m, addr, err := parseStatus(strings.Fields(flags))
		if err != nil || m != p910 || !isUSB(addr) || usbSerial(addr) != "001Ab" {
			t.Fatal(flags, m, addr, err)
		}
		o, err := parsePrint(strings.Fields("print --dry-run --model P710BT "+flags+" X"), nil)
		if err != nil || o.model != p710 || o.compress || o.addr != addr {
			t.Fatal(flags, o, err)
		}
	}
	for _, flags := range []string{"--usb-serial=", "--usb-serial --dry-run", "--usb-serial A --usb-serial B", "--usb-serial A --bluetooth 00:11:22:33:44:55", "--model P900W --network 192.0.2.1 --usb-serial A"} {
		if _, _, err := parseStatus(strings.Fields(flags)); err == nil {
			t.Fatal(flags)
		}
		if _, err := parsePrint(strings.Fields("print --width 12 "+flags+" X"), nil); err == nil {
			t.Fatal(flags)
		}
	}
}

func TestUSBSerialMCP(t *testing.T) {
	serial := "001Ab"
	empty := ""
	for _, d := range []destination{{USBSerial: &empty}, {USBSerial: &serial, Transport: "bluetooth"}, {USBSerial: &serial, Address: "00:11:22:33:44:55"}, {USBSerial: &serial, Transport: "network", Model: "P900W", Address: "192.0.2.1"}} {
		if _, _, err := d.resolve(); err == nil {
			t.Fatal(d)
		}
	}
	stop := errors.New("mock connection")
	calls := 0
	s := printerMCP{connect: func(m model, addr string, _ usePrinter) error {
		calls++
		if m != p910 || !isUSB(addr) || usbSerial(addr) != "001Ab" {
			t.Fatal(m, addr)
		}
		return stop
	}}
	d := destination{USBSerial: &serial}
	if _, _, err := s.status(t.Context(), d); !errors.Is(err, stop) {
		t.Fatal(err)
	}
	_, p, err := s.plan(t.Context(), batchInput{destination: d, Labels: []labelInput{{Text: "A"}}})
	if err != nil || p.USBSerial != serial || p.Address != "" || p.Transport != "usb" || p.Compressed || p.Experimental || calls != 1 {
		t.Fatal(p, err)
	}
	serial = "changed"
	if _, _, err = s.print(t.Context(), printRequest{p.PlanID, true}); !errors.Is(err, stop) || calls != 2 || s.pending != nil {
		t.Fatal(calls, err)
	}
}
