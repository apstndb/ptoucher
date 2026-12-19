package main

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"sort"
	"strings"
	"time"
)

type candidate struct {
	m    model
	addr string
}

func (c candidate) transport() string {
	if isUSB(c.addr) {
		return "usb"
	}
	if isNetwork(c.addr) {
		return "network"
	}
	return "bluetooth"
}
func (c candidate) String() string {
	return fmt.Sprintf("%s %s", c.m, c.addr)
}

func (c candidate) destination() destination {
	d := destination{Model: c.m.String(), Transport: c.transport()}
	switch d.Transport {
	case "usb":
		if serial := usbSerial(c.addr); serial != "" {
			d.USBSerial = &serial
		}
	case "network":
		d.Address = strings.TrimPrefix(c.addr, networkPrefix)
	default:
		d.Address = c.addr
	}
	return d
}

// A paired name can collide or be renamed. Only collapse one-to-one
// matches based on a verified serial and a complete USB descriptor.
func (s *selector) preferUSB(matches []candidate, observed map[candidate]printerStatus) ([]candidate, error) {
	usb := map[string]int{}
	for _, c := range matches {
		if c.m == p910 && isUSB(c.addr) {
			if id := usbUnit(c.m, usbSerial(c.addr)); id != "" {
				usb[id]++
			}
		}
	}
	if len(usb) == 0 || s.probe == nil {
		return matches, nil
	}
	bt := map[string]int{}
	ids := make([]string, len(matches))
	for i, c := range matches {
		if c.m != p910 || c.transport() != "bluetooth" {
			continue
		}
		// A cache hit can remove only the duplicate Bluetooth route.
		// Never reuse cached status for cassette checks.
		if id := s.cache.lookup(c, time.Now()); usb[id] == 1 {
			ids[i] = id
			bt[id]++
			continue
		}
		st, err := s.probe(c)
		if err != nil {
			return nil, fmt.Errorf("cannot verify Bluetooth identity for %s, specify a transport: %w", c, err)
		}
		if !validUnit(st.Serial) {
			return nil, fmt.Errorf("cannot verify Bluetooth identity for %s, specify a transport", c)
		}
		observed[c] = st
		ids[i] = st.Serial
		bt[st.Serial]++
	}
	var out []candidate
	for i, c := range matches {
		if id := ids[i]; id != "" && usb[id] == 1 && bt[id] == 1 {
			continue
		}
		out = append(out, c)
	}
	return out, nil
}

var errUSBDisabled = fmt.Errorf("built without libusb")

type inventoryFunc func(string) ([]candidate, error)

func localInventory(transport string) ([]candidate, error) {
	var out []candidate
	if transport == "usb" || transport == "" && usbEnabled {
		inventory, err := usbInventory()
		if err != nil {
			return nil, err
		}
		for m, serials := range inventory {
			for _, s := range serials {
				addr := "usb"
				if s != "" {
					addr = usbPrefix + s
				}
				out = append(out, candidate{m: m, addr: addr})
			}
		}
	}
	if transport == "" || transport == "bluetooth" {
		for i, p := range profiles {
			if !p.Transports.Bluetooth.live() {
				continue
			}
			for _, a := range model(i).pairedAddresses() {
				mac, err := net.ParseMAC(a)
				if err != nil || len(mac) != 6 {
					return nil, fmt.Errorf("invalid paired address for %s", p.Name)
				}
				out = append(out, candidate{model(i), mac.String()})
			}
		}
	}
	return out, nil
}

type selector struct {
	cache     identityCache
	inventory inventoryFunc
	network   networkPrinters
	detectIP  func(string) (model, error)
	width     float64
	autoWidth bool
	detected  byte // Width from a unique tape match, in wire units.
	tape      tapeSpec
	probe     func(candidate) (printerStatus, error)
}

func cliSelector() selector {
	s := printerMCP{connect: mcpConnect}
	return selector{cache: localIdentityCache(), inventory: localInventory, detectIP: detectNetworkModel, probe: func(c candidate) (printerStatus, error) { return s.readStatus(context.Background(), c) }}
}

func wireWidth(mm float64) byte {
	for w := range bands {
		if millimeters(w) == mm {
			return w
		}
	}
	return 0
}

func (d destination) normalize() (destination, error) {
	if d.Select != "" && d.Select != "auto" && d.Select != "unique" {
		return d, fmt.Errorf("select must be auto or unique")
	}
	if d.Transport == "auto" {
		d.Transport = ""
	}
	if d.Model != "" {
		m, err := parseModel(d.Model)
		if err != nil {
			return d, err
		}
		d.Model = m.String()
	}
	if d.USBSerial != nil {
		if d.Address != "" || d.Transport != "" && d.Transport != "usb" || !validSerial(*d.USBSerial) {
			return d, fmt.Errorf("invalid or conflicting USB serial")
		}
		d.Transport = "usb"
	}
	if d.Address != "" {
		if ip, err := netip.ParseAddr(d.Address); err == nil {
			if d.Transport != "" && d.Transport != "network" {
				return d, fmt.Errorf("IP address requires network transport")
			}
			if !ip.Unmap().IsGlobalUnicast() || ip.Zone() != "" {
				return d, fmt.Errorf("invalid printer IP")
			}
			d.Transport = "network"
			d.Address = ip.Unmap().String()
		} else {
			mac, err := net.ParseMAC(d.Address)
			if err != nil || len(mac) != 6 || d.Transport != "" && d.Transport != "bluetooth" {
				return d, fmt.Errorf("expected a compatible Classic address or printer IP")
			}
			d.Transport = "bluetooth"
			d.Address = mac.String()
		}
	}
	switch d.Transport {
	case "", "usb", "bluetooth", "network":
	default:
		return d, fmt.Errorf("unknown transport %q", d.Transport)
	}
	return d, nil
}

// Network candidates come exclusively from the MCP server's allowlist or
// an explicitly supplied CLI IP. Mixed PT-P910BT candidates also require identification.
func (s *selector) selectPrinter(d destination, planning bool) (destination, bool, error) {
	s.detected = 0
	d, err := d.normalize()
	if err != nil {
		return d, false, err
	}
	if d.Transport == "network" && d.Address != "" && d.Model == "" && s.detectIP != nil {
		if planning && !s.needsStatus() {
			return d, false, fmt.Errorf("specify --model for offline IP planning")
		}
		m, err := s.detectIP(d.Address)
		if err != nil {
			return d, false, err
		}
		d.Model = m.String()
	}
	// Only an empty, successfully checked tier permits trying another.
	// Never redirect a failed connection or break ties by enumeration order.
	transports := []string{d.Transport}
	if d.Select != "unique" && d.Transport == "" {
		transports = []string{"usb", "bluetooth", "network"}
	}
	var matches []candidate
	for _, transport := range transports {
		tier := d
		tier.Transport = transport
		matches, err = s.candidates(tier)
		if err == errUSBDisabled && d.Transport == "" {
			continue
		}
		if err != nil {
			if err == errUSBDisabled && planning && !s.needsStatus() {
				return d, true, nil
			}
			return d, false, err
		}
		if len(matches) > 0 {
			break
		}
	}
	switch len(matches) {
	case 0:
		if s.filtering() {
			return d, false, fmt.Errorf("no matching printer for the requested tape")
		}
		if d.Transport == "network" {
			return d, false, fmt.Errorf("no matching network printer configured, specify model and IP")
		}
		if planning && !s.needsStatus() {
			return d, true, nil
		}
		if d.USBSerial != nil {
			return d, false, fmt.Errorf("no USB printer matches the specified serial")
		}
		return d, false, fmt.Errorf("no matching printer found, check model and transport or run discover")
	case 1:
		return matches[0].destination(), false, nil
	default:
		var labels []string
		for _, c := range matches {
			labels = append(labels, c.String())
		}
		sort.Strings(labels)
		return d, false, fmt.Errorf("multiple printers match (%s), specify model, transport, address or USB serial", strings.Join(labels, ", "))
	}
}

func (s *selector) candidates(d destination) ([]candidate, error) {
	var all []candidate
	var err error
	if d.Model != "" && d.Address != "" {
		m, addr, err := d.resolve()
		if err != nil {
			return nil, err
		}
		if !s.needsStatus() {
			return []candidate{{m: m, addr: addr}}, nil
		}
		if isNetwork(addr) && s.detectIP == nil && !s.network.allows(m, addr) {
			return nil, fmt.Errorf("network target not configured")
		}
		all = []candidate{{m: m, addr: addr}}
	} else {
		if d.Transport != "network" {
			all, err = s.inventory(d.Transport)
			if err != nil {
				return nil, err
			}
		}
		if d.Transport == "" || d.Transport == "network" {
			for addr, m := range s.network {
				all = append(all, candidate{m: m, addr: addr})
			}
		}
	}
	var matches []candidate
	for _, c := range all {
		if d.Model != "" && d.Model != c.m.String() || d.Transport != "" && d.Transport != c.transport() {
			continue
		}
		if !profiles[c.m].Transports.forAddress(c.addr).live() {
			continue
		}
		if d.USBSerial != nil && usbSerial(c.addr) != *d.USBSerial {
			continue
		}
		if d.Address != "" && d.Address != c.destination().Address {
			continue
		}
		matches = append(matches, c)
	}
	observed := make(map[candidate]printerStatus)
	if d.Select == "unique" {
		matches, err = s.preferUSB(matches, observed)
		if err != nil {
			return nil, err
		}
	}
	// Width detection alone may only contact an already unique target.
	if s.filtering() || (s.autoWidth && len(matches) == 1) {
		return s.matchTape(matches, observed)
	}
	return matches, nil
}

func (s *selector) matchTape(matches []candidate, observed map[candidate]printerStatus) ([]candidate, error) {
	if s.probe == nil {
		return nil, fmt.Errorf("tape matching requires status access")
	}
	var result []candidate
	seen := make(map[string]bool)
	for _, c := range matches {
		key := c.String()
		if seen[key] || c.m == e550 && isNetwork(c.addr) {
			return nil, fmt.Errorf("cannot verify a unique printer and tape for %s", c)
		}
		seen[key] = true
	}
	for _, c := range matches {
		st, already := observed[c]
		if !already {
			var err error
			st, err = s.probe(c)
			if err != nil {
				return nil, fmt.Errorf("cannot verify tape for %s: %w", c, err)
			}
		}
		w := wireWidth(st.WidthMM)
		if w == 0 {
			return nil, fmt.Errorf("unknown tape width for %s", c)
		}
		if !st.Idle {
			return nil, fmt.Errorf("%s is not ready", c)
		}
		ok, err := s.tape.matches(tapeSpec{tapeName(st.Media), tapeName(st.Background), tapeName(st.TextColor)})
		if err != nil {
			return nil, fmt.Errorf("cannot verify tape for %s: %w", c, err)
		}
		if ok && (s.width == 0 || st.WidthMM == s.width) {
			s.detected = w
			result = append(result, c)
		}
	}
	return result, nil
}
