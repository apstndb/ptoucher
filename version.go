package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"runtime"
	"runtime/debug"
	"strings"
)

// Release builds can set -ldflags "-X main.version=0.1.0".
// A versioned go install already records its module version.
var version string

func appVersion() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return strings.TrimPrefix(info.Main.Version, "v")
	}
	return "0.1.0-dev"
}

// These describe the binary, independently of profiles or attached devices.
type buildInfo struct {
	Version   string `json:"version"`
	GoVersion string `json:"goVersion"`
	OS        string `json:"os"`
	Arch      string `json:"arch"`
	USB       bool   `json:"usb"`
	Bluetooth bool   `json:"bluetooth"`
	Network   bool   `json:"network"`
}

func currentBuild() buildInfo {
	return buildInfo{Version: appVersion(), GoVersion: runtime.Version(), OS: runtime.GOOS, Arch: runtime.GOARCH, USB: usbEnabled, Bluetooth: true, Network: true}
}

func (b buildInfo) links() string {
	usb := "disabled (rebuild with -tags libusb)"
	if b.USB {
		usb = "enabled (libusb)"
	}
	return "Bluetooth Classic and network enabled, USB " + usb
}

func writeVersion(w io.Writer, args []string) error {
	fs := flag.NewFlagSet("version", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	asJSON := fs.Bool("json", false, "")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("usage: ptoucher version [--json]")
	}
	b := currentBuild()
	if *asJSON {
		return json.NewEncoder(w).Encode(b)
	}
	_, err := fmt.Fprintf(w, "ptoucher %s  %s/%s  %s\nBuild: %s\n", b.Version, b.OS, b.Arch, b.GoVersion, b.links())
	return err
}
