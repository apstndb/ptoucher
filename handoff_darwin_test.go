package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestUSBHandoff(t *testing.T) {
	base := filepath.Join(t.TempDir(), "printer.lock")
	check := func(m model, now time.Time, want time.Duration) {
		t.Helper()
		got, err := usbWait(base, m, now)
		if err != nil || got != want {
			t.Fatalf("wait = %v, %v, want %v", got, err, want)
		}
	}
	check(p910, time.Now(), 0)
	if err := recordUSBClose(base, p910); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(usbMarkerPrefix(base, p910) + "*")
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	info, err := os.Stat(files[0])
	if err != nil {
		t.Fatal(err)
	}
	start := info.ModTime()
	check(p950, start, 0)
	check(p910, start.Add(-time.Hour), 5*time.Second)
	check(p910, start, 5*time.Second)
	check(p910, start.Add(2150*time.Millisecond), 2850*time.Millisecond)
	check(p910, start.Add(5*time.Second), 0)
	check(p910, start.Add(6*time.Second), 0)
	other := usbMarkerPrefix(base, p910) + "99999999"
	if err := os.WriteFile(other, nil, 0600); err != nil {
		t.Fatal(err)
	}
	later := start.Add(3 * time.Second)
	if err := os.Chtimes(other, later, later); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, usbMarkerPrefix(base, p910)+"99999998"); err != nil {
		t.Fatal(err)
	}
	check(p910, start.Add(6*time.Second), 2*time.Second)
}
