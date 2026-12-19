package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"strings"
	"testing"
)

func TestVersion(t *testing.T) {
	old := version
	t.Cleanup(func() { version = old })
	version = "0.1.0-test.3"
	var b bytes.Buffer
	if err := writeVersion(&b, []string{"--json"}); err != nil {
		t.Fatal(err)
	}
	var got buildInfo
	if err := json.Unmarshal(b.Bytes(), &got); err != nil || got != currentBuild() || got.Version != version || got.USB != usbEnabled || !got.Network || !got.Bluetooth {
		t.Fatal(err, b.String())
	}
	b.Reset()
	if err := writeVersion(&b, nil); err != nil || !strings.Contains(b.String(), version) || !strings.Contains(b.String(), got.links()) {
		t.Fatal(err, b.String())
	}
	if err := writeVersion(&b, []string{"extra"}); err == nil {
		t.Fatal("unexpected operand")
	}
}

func TestCommandHelp(t *testing.T) {
	for _, name := range []string{"discover", "status", "models", "tapes", "version", "print", "preview", "mcp"} {
		text, err := helpFor([]string{name})
		if err != nil || !strings.HasPrefix(text, "Usage: ptoucher "+name) || !strings.Contains(usage, name) {
			t.Fatal(name, err)
		}
		for _, opt := range []string{"-h", "--help"} {
			if err := run([]string{name, opt}); !errors.Is(err, flag.ErrHelp) {
				t.Fatal(name, err)
			}
		}
	}
	if _, err := helpFor([]string{"internal-rfcomm"}); err == nil {
		t.Fatal("private worker exposed")
	}
	if !strings.Contains(commandHelp["print"], "--dry-run") || strings.Contains(commandHelp["status"], "--dry-run") {
		t.Fatal("wrong help scope")
	}
	o, err := parsePrint([]string{"preview", "--offline", "--", "--help"}, nil)
	if err != nil || len(o.labels) != 1 || o.labels[0] != "--help" {
		t.Fatal(err, o.labels)
	}
}
