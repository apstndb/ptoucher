package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const usbQuietPeriod = 5 * time.Second

// Before RFCOMM open we only know the model. See DESIGN.md. Each user
// replaces their own empty marker in the sticky temporary directory.
// Only mtime matters. No writable shared file or printer ID is needed.
func usbMarkerPrefix(base string, m model) string {
	return base + ".usb-close." + m.String() + "."
}

func recordUSBClose(base string, m model) error {
	prefix := usbMarkerPrefix(base, m)
	f, err := os.CreateTemp(filepath.Dir(base), ".ptoucher-close-*")
	if err != nil {
		return err
	}
	if err = f.Close(); err == nil {
		err = os.Rename(f.Name(), prefix+strconv.Itoa(os.Getuid()))
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}

func usbWait(base string, m model, now time.Time) (time.Duration, error) {
	dir, prefix := filepath.Split(usbMarkerPrefix(base, m))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, err
	}
	var latest time.Time
	for _, entry := range entries {
		uid, ok := strings.CutPrefix(entry.Name(), prefix)
		if !ok {
			continue
		}
		if _, err := strconv.ParseUint(uid, 10, 32); err != nil {
			continue
		}
		info, err := entry.Info()
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return 0, err
		}
		if !info.Mode().IsRegular() {
			continue
		}
		if info.ModTime().After(latest) {
			latest = info.ModTime()
		}
	}
	// A clock correction or future timestamp must never extend the wait.
	return usbQuietPeriod - min(usbQuietPeriod, max(0, now.Sub(latest))), nil
}

func waitAfterUSB(m model) error {
	// Caller holds the identification or exclusive model lock, so no USB
	// session of this model can start between this check and RFCOMM open.
	delay, err := usbWait(printerLockPath, m, time.Now())
	if err != nil {
		return fmt.Errorf("check USB close time: %w", err)
	}
	if delay > 0 {
		fmt.Fprintf(os.Stderr, "Bluetooth waiting %s after USB close\n", delay.Round(time.Millisecond))
		time.Sleep(delay)
	}
	return nil
}
