package main

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// The zero value preserves the original PT-P910BT defaults for both APIs.
type model uint8

const (
	p910 model = iota
	p900
	p900w
	p950
	p710
	p750
	e550
	p700
	h500
	e500
)

type support string

const (
	verified      support = "verified"
	experimental  support = "experimental"
	offlineOnly   support = "offline_only"
	unimplemented support = "unimplemented"
	unsupported   support = "unsupported"
)

func (s support) live() bool { return s == verified || s == experimental }

// Status describes ptoucher support for the printer link, independent of
// device presence, build tags and the transport used to reach the MCP server.
type transports struct {
	USB       support `json:"usb"`
	Bluetooth support `json:"bluetooth"`
	Network   support `json:"network"`
}

func (t transports) forAddress(addr string) support {
	if isUSB(addr) {
		return t.USB
	}
	if isNetwork(addr) {
		return t.Network
	}
	return t.Bluetooth
}

type profile struct {
	Name        string     `json:"model"`
	PID         uint16     `json:"usbProductId"`
	DPI         int        `json:"dpi"`
	MaxWidth    int        `json:"maxWidthMm"`
	HalfCut     bool       `json:"halfCut"`
	MaxInterval int        `json:"maxCutInterval"`
	Transports  transports `json:"transports"`
	code        byte
	rowCommand  byte
	notify      bool
}

// See DESIGN.md for the three Brother raster command references. Each
// family has its own command list, including different case for G/g.
var profiles = [...]profile{
	p910: {Name: "PT-P910BT", PID: 0x20c7, code: 'x', DPI: 360, MaxWidth: 36, HalfCut: true, MaxInterval: 255, rowCommand: 'G', notify: true,
		Transports: transports{USB: verified, Bluetooth: verified, Network: unsupported}},
	p900: {Name: "PT-P900", PID: 0x2083, code: 'q', DPI: 360, MaxWidth: 36, HalfCut: true, MaxInterval: 255, rowCommand: 'G', notify: true,
		Transports: transports{USB: experimental, Bluetooth: unsupported, Network: unsupported}},
	p900w: {Name: "PT-P900W", PID: 0x2085, code: 'o', DPI: 360, MaxWidth: 36, HalfCut: true, MaxInterval: 255, rowCommand: 'G', notify: true,
		Transports: transports{USB: experimental, Bluetooth: unsupported, Network: experimental}},
	p950: {Name: "PT-P950NW", PID: 0x2086, code: 'p', DPI: 360, MaxWidth: 36, HalfCut: true, MaxInterval: 255, rowCommand: 'G', notify: true,
		Transports: transports{USB: experimental, Bluetooth: experimental, Network: experimental}},
	p710: {Name: "PT-P710BT", PID: 0x20af, DPI: 180, MaxWidth: 24, rowCommand: 'G', notify: true,
		Transports: transports{USB: experimental, Bluetooth: unimplemented, Network: unsupported}},
	p750: {Name: "PT-P750W", PID: 0x2062, code: 'h', DPI: 180, MaxWidth: 24, HalfCut: true, MaxInterval: 99, rowCommand: 'G', notify: true,
		Transports: transports{USB: offlineOnly, Bluetooth: unsupported, Network: experimental}},
	e550: {Name: "PT-E550W", PID: 0x2060, code: 'f', DPI: 180, MaxWidth: 24, HalfCut: true, MaxInterval: 99, rowCommand: 'G', notify: true,
		Transports: transports{USB: offlineOnly, Bluetooth: unsupported, Network: experimental}},
	p700: {Name: "PT-P700", PID: 0x2061, code: 'g', DPI: 180, MaxWidth: 24, rowCommand: 'g',
		Transports: transports{USB: experimental, Bluetooth: unsupported, Network: unsupported}},
	h500: {Name: "PT-H500", PID: 0x205e, code: 'd', DPI: 180, MaxWidth: 24, rowCommand: 'g',
		Transports: transports{USB: experimental, Bluetooth: unsupported, Network: unsupported}},
	e500: {Name: "PT-E500", PID: 0x205f, code: 'e', DPI: 180, MaxWidth: 24, rowCommand: 'g',
		Transports: transports{USB: experimental, Bluetooth: unsupported, Network: unsupported}},
}

func parseModel(name string) (model, error) {
	if name == "" {
		return p910, nil
	}
	for i, p := range profiles {
		if strings.EqualFold(name, p.Name) || strings.EqualFold(name, p.Name[3:]) {
			return model(i), nil
		}
	}
	return 0, fmt.Errorf("unknown printer model %q (see ptoucher models)", name)
}

func (m model) String() string { return profiles[m].Name }

func listModels() { writeModels(os.Stdout) }

func writeModels(w io.Writer) {
	fmt.Fprintln(w, "Build:", currentBuild().links())
	const format = "%-11s  %-12s  %-13s  %-13s  %3v  %6v  %8v  %12v\n"
	fmt.Fprintf(w, format, "Model", "USB", "Bluetooth", "Network", "DPI", "Max mm", "Half cut", "Max interval")
	for _, p := range profiles {
		t := p.Transports
		fmt.Fprintf(w, format, p.Name, t.USB, t.Bluetooth, t.Network, p.DPI, p.MaxWidth, p.HalfCut, p.MaxInterval)
	}
}

// 180 dpi models use a centered 128-pin head (section 2, TZe table).
var bands180 = map[byte]band{4: {24, 52}, 6: {32, 48}, 9: {50, 39}, 12: {70, 29}, 18: {112, 8}, 24: {128, 0}}

func (m model) rowBytes() int {
	if profiles[m].DPI == 180 {
		return 16
	}
	return 70
}

func (m model) geometry() map[byte]band {
	if profiles[m].DPI == 180 {
		return bands180
	}
	return bands
}

func (m model) checkAddress(addr string) error {
	status := profiles[m].Transports.forAddress(addr)
	if !status.live() && status != offlineOnly {
		link := "Bluetooth"
		if isNetwork(addr) {
			link = "network"
		}
		if isUSB(addr) {
			link = "USB"
		}
		return fmt.Errorf("%s %s is %s", m, link, status)
	}
	if addr == "" && m != p910 {
		return fmt.Errorf("%s requires an explicit Bluetooth address", m)
	}
	return nil
}

func (m model) checkLive(addr string) error {
	if profiles[m].Transports.forAddress(addr) == offlineOnly {
		return fmt.Errorf("%s is offline only: preflight status unavailable", m)
	}
	return m.checkAddress(addr)
}

func (o printOptions) checkProfile() error {
	p := profiles[o.model]
	if o.tape != (tapeSpec{}) && o.needsMediaConfirmation() {
		return fmt.Errorf("PT-E550W network cannot verify tape attributes")
	}
	if specialMedia(o.tape.Media) && !o.special {
		return fmt.Errorf("fabric and satin require special tape mode")
	}
	if o.tape.Media != "" && !o.model.supportsMedia(string(o.tape.Media)) {
		return fmt.Errorf("unsupported media for %s", o.model)
	}
	if o.allowUnverifiedMedia && !o.needsMediaConfirmation() {
		return fmt.Errorf("manual media confirmation is only for PT-E550W network printing")
	}
	if o.width != 0 && o.model.geometry()[o.width].height == 0 {
		return fmt.Errorf("%s does not support %s tape", o.model, widthName(o.width))
	}
	if o.halfCut && !p.HalfCut {
		return fmt.Errorf("%s has no half cutter", o.model)
	}
	if o.cutEvery > p.MaxInterval {
		return fmt.Errorf("%s does not support cut-every %d", o.model, o.cutEvery)
	}
	if o.special && p.DPI == 180 {
		return fmt.Errorf("%s supports only standard laminated and non-laminated tape in ptoucher", o.model)
	}
	return o.model.checkAddress(o.addr)
}
