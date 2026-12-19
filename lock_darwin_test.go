package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestPrinterLock(t *testing.T) {
	if path := os.Getenv("PTOUCHER_TEST_CONTENDER"); path != "" {
		err := withPrinterLock(path, func() error {
			t.Fatal("contender entered session")
			return nil
		})
		if !errors.Is(err, errPrinterBusy) {
			t.Fatalf("expected busy, got %v", err)
		}
		return
	}
	path := filepath.Join(t.TempDir(), "printer.lock")
	failure := errors.New("session failed")
	err := withPrinterLock(path, func() error {
		cmd := exec.Command(os.Args[0], "-test.run=^TestPrinterLock$")
		cmd.Env = append(os.Environ(), "PTOUCHER_TEST_CONTENDER="+path)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("contender: %v %s", err, out)
		}
		return failure
	})
	if !errors.Is(err, failure) {
		t.Fatal(err)
	}
	first, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := withPrinterLock(path, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if last, err := os.Stat(path); err != nil || !os.SameFile(first, last) {
		t.Fatal("lock file must persist across sessions", err)
	}
}

func TestPrinterLockRejectsUnsafePaths(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, nil, 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{dir, link} {
		if err := withPrinterLock(path, func() error {
			t.Fatal("unsafe lock path", path)
			return nil
		}); err == nil {
			t.Fatal(path)
		}
	}
}
