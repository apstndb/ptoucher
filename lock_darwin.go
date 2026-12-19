package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"syscall"
)

// Retain a shared lock here to exclude older builds that take it exclusively.
const printerLockPath = "/private/tmp/ptoucher.lock"

var errPrinterBusy = errors.New("printer busy: another ptoucher operation is in progress on this Mac")

func withPrinterLock(path string, run func() error) error {
	var locks lockSet
	defer locks.close()
	if _, err := locks.take(path, syscall.LOCK_EX); err != nil {
		return err
	}
	return run()
}

type lockSet []*os.File

func (ls *lockSet) close() {
	for i := len(*ls) - 1; i >= 0; i-- {
		(*ls)[i].Close()
	}
	*ls = nil
}

func (ls *lockSet) take(path string, mode int) (*os.File, error) {
	f, err := openLock(path)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), mode|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errPrinterBusy
		}
		return nil, err
	}
	*ls = append(*ls, f)
	return f, nil
}

func openLock(path string) (*os.File, error) {
	// Darwin permits exclusive flock on a read-only descriptor. The file
	// contains no data. Avoid following symlinks or blocking on a FIFO.
	const flags = os.O_RDONLY | syscall.O_NOFOLLOW | syscall.O_NONBLOCK
	f, err := os.OpenFile(path, flags|os.O_CREATE|os.O_EXCL, 0444)
	if err == nil {
		// A restrictive umask must not exclude other local accounts.
		if err = f.Chmod(0444); err != nil {
			f.Close()
			return nil, fmt.Errorf("set printer lock permissions: %w", err)
		}
	} else if errors.Is(err, os.ErrExist) {
		f, err = os.OpenFile(path, flags, 0)
	}
	if err != nil {
		return nil, fmt.Errorf("open printer lock: %w", err)
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		f.Close()
		return nil, fmt.Errorf("invalid printer lock file %s", path)
	}
	return f, nil
}

// The owner lives in the process with the device handle, including the
// RFCOMM worker. Close the handle before releasing any session locks.
type deviceLocks struct {
	lockSet
	base      string
	bootstrap *os.File
}

func (l *deviceLocks) key(kind, value string) string {
	return fmt.Sprintf("%s.%s.%x", l.base, kind, sha256.Sum256([]byte(value)))
}

func (l *deviceLocks) begin(base string, m model, addr string) error {
	l.base = base
	if _, err := l.take(base, syscall.LOCK_SH); err != nil {
		return err
	}
	usb := isUSB(addr)
	unit := usbUnit(m, usbSerial(addr))
	// Unidentified USB devices and experimental links without a verified
	// cross-transport ID must exclude all other sessions for their model.
	mode := syscall.LOCK_EX
	if usb && unit != "" || !usb && m == p910 {
		mode = syscall.LOCK_SH
	}
	if _, err := l.take(l.key("model", m.String()), mode); err != nil {
		return err
	}
	if !usb {
		if _, err := l.take(l.key("classic", addr), syscall.LOCK_EX); err != nil {
			return err
		}
	}
	if m == p910 {
		if !usb {
			// A new Classic connection cannot send even ESC i S while USB may
			// be printing on this unit. Drop this gate only after pinning the ID.
			var err error
			l.bootstrap, err = l.take(l.key("identify", m.String()), syscall.LOCK_EX)
			return err
		}
		if _, err := l.take(l.key("identify", m.String()), syscall.LOCK_SH); err != nil {
			return err
		}
	}
	if unit != "" {
		return l.pin(m, unit)
	}
	return nil
}

func (l *deviceLocks) pin(m model, unit string) error {
	if _, err := l.take(l.key("unit", m.String()+"/"+unit), syscall.LOCK_EX); err != nil {
		return err
	}
	if l.bootstrap != nil {
		return syscall.Flock(int(l.bootstrap.Fd()), syscall.LOCK_UN)
	}
	return nil
}

func withInventoryLock(run func() error) error {
	var locks lockSet
	defer locks.close()
	if _, err := locks.take(printerLockPath, syscall.LOCK_SH); err != nil {
		return err
	}
	return run()
}

// Until LAN identity is verified, exclude other links for each possible
// model during SNMP detection. Unrelated models can continue printing.
func withNetworkLock(addr string, models []model, run func() error) error {
	l := deviceLocks{base: printerLockPath}
	defer l.close()
	if _, err := l.take(l.base, syscall.LOCK_SH); err != nil {
		return err
	}
	for _, m := range models {
		if _, err := l.take(l.key("model", m.String()), syscall.LOCK_EX); err != nil {
			return err
		}
	}
	if _, err := l.take(l.key("network", addr), syscall.LOCK_EX); err != nil {
		return err
	}
	return run()
}
