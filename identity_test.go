package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestUnitIdentity(t *testing.T) {
	const id = "00AbC1234"
	const header = "\x00\x01\x00\x09\x00"
	got, err := parseSerial([]byte(header + id))
	if err != nil || got != id || usbUnit(p910, "000"+id) != got {
		t.Fatal(got, err)
	}
	for _, bad := range []string{"", id, "001" + id, "000" + id + "0", "000ABCD/1234", "000ABCD\x001234"} {
		if usbUnit(p910, bad) != "" {
			t.Fatal(bad)
		}
	}
	for _, bad := range []string{"", header, header + id + "0", header + "ABCDE123", header + "ABCDE123\x00", "\x00\x01\x00\x08\x00" + id} {
		if _, err := parseSerial([]byte(bad)); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
}

func TestIdentitySelection(t *testing.T) {
	a := candidate{p910, "usb:000ABCDE1234"}
	b := candidate{p910, "00:11:22:33:44:55"}
	for _, tc := range []struct {
		name, id string
		extra    []candidate
		fail     bool
	}{
		{"match", "ABCDE1234", nil, false}, {"suffix", "XXXXX1234", nil, true}, {"case", "abcde1234", nil, true},
		{"missing", "", nil, true}, {"duplicate USB", "ABCDE1234", []candidate{a}, true},
		{"duplicate Bluetooth", "ABCDE1234", []candidate{{p910, "00:11:22:33:44:56"}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			s := printerMCP{inventory: fixture(append([]candidate{a, b}, tc.extra...)...), connect: func(m model, addr string, use usePrinter) error {
				calls++
				if isUSB(addr) {
					t.Fatal("unexpected USB probe")
				}
				frame := make([]byte, 32)
				copy(frame, "\x80\x20B0x0")
				return use(frame, tc.id, nil)
			}}
			o, err := s.options(t.Context(), batchInput{destination: destination{Select: "unique"}, Labels: []labelInput{{Text: "A"}}})
			if (err != nil) != tc.fail || err == nil && o.addr != a.addr || calls == 0 {
				t.Fatal(err, o.addr, calls)
			}
		})
	}
	s := selector{inventory: fixture(a, b), probe: func(candidate) (printerStatus, error) { return printerStatus{}, errPrinterBusy }}
	if _, _, err := s.parseStatus([]string{"--select", "unique"}); !errors.Is(err, errPrinterBusy) {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"--usb"}, {"--bluetooth", "auto"}} {
		if _, _, err := s.parseStatus(args); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDeviceLocks(t *testing.T) {
	if base := os.Getenv("PTOUCHER_UNIT_LOCK_TEST"); base != "" {
		var l deviceLocks
		defer l.close()
		err := l.begin(base, p910, "usb:000ABCDE1234")
		if !errors.Is(err, errPrinterBusy) {
			t.Fatalf("second process: %v", err)
		}
		return
	}
	base := filepath.Join(t.TempDir(), "base")
	var bt deviceLocks
	defer bt.close()
	const mac = "00:11:22:33:44:55"
	check := func(m model, addr string, busy bool) {
		t.Helper()
		var other deviceLocks
		defer other.close()
		err := other.begin(base, m, addr)
		if busy && !errors.Is(err, errPrinterBusy) || !busy && err != nil {
			t.Fatal(m, addr, busy, err)
		}
	}
	if err := bt.begin(base, p910, mac); err != nil {
		t.Fatal(err)
	}
	check(p910, "usb:000ABCDE1234", true)
	check(p900, "usb:X", false)
	if err := bt.pin(p910, "ABCDE1234"); err != nil {
		t.Fatal(err)
	}
	check(p910, mac, true)
	check(p910, "00:11:22:33:44:56", false)
	check(p910, "usb", true)
	check(p910, "usb:000ABCDE1234", true)
	check(p910, "usb:000XXXXX1234", false)
	cmd := exec.Command(os.Args[0], "-test.run=^TestDeviceLocks$")
	cmd.Env = append(os.Environ(), "PTOUCHER_UNIT_LOCK_TEST="+base)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	bt.close()
	var usb deviceLocks
	defer usb.close()
	if err := usb.begin(base, p910, "usb:000ABCDE1234"); err != nil {
		t.Fatal(err)
	}
	check(p910, mac, true)
	check(p910, "usb:000XXXXX1234", false)
	check(p910, "usb:000ABCDE1234", true)
	if err := withPrinterLock(base, func() error { return nil }); !errors.Is(err, errPrinterBusy) {
		t.Fatal(err)
	}
}
