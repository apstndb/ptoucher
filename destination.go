package main

import (
	"flag"
	"fmt"
	"net"
	"strings"
	"unicode"
	"unicode/utf8"
)

func destinationFlags(fs *flag.FlagSet) *destination {
	d := new(destination)
	fs.Func("select", "", func(v string) error {
		if d.Select != "" || v != "auto" && v != "unique" {
			return fmt.Errorf("specify --select once with auto or unique")
		}
		d.Select = v
		return nil
	})
	choose := func(transport, address string) error {
		if d.Transport != "" {
			return fmt.Errorf("choose only one printer transport")
		}
		d.Transport, d.Address = transport, address
		return nil
	}
	fs.BoolFunc("usb", "", func(v string) error {
		if v != "true" {
			return fmt.Errorf("use --usb without a value")
		}
		return choose("usb", "")
	})
	fs.Func("usb-serial", "", func(s string) error {
		if d.USBSerial != nil {
			return fmt.Errorf("specify --usb-serial once")
		}
		d.USBSerial = &s
		return nil
	})
	fs.Func("address", "", func(v string) error {
		if v == "" {
			return fmt.Errorf("missing address")
		}
		return choose("auto", v)
	})
	for _, transport := range []string{"network", "bluetooth"} {
		fs.Func(transport, "", func(v string) error {
			if v == "" {
				return fmt.Errorf("--%s requires an address", transport)
			}
			if transport == "bluetooth" && v == "auto" {
				v = ""
			}
			return choose(transport, v)
		})
	}
	return d
}

const usbPrefix = "usb:"

func isUSB(addr string) bool { return addr == "usb" || strings.HasPrefix(addr, usbPrefix) }
func usbSerial(addr string) string {
	s, ok := strings.CutPrefix(addr, usbPrefix)
	if !ok {
		return ""
	}
	return s
}

func validSerial(s string) bool {
	return s != "" && utf8.ValidString(s) && strings.TrimSpace(s) == s && strings.IndexFunc(s, unicode.IsControl) == -1 && !strings.HasPrefix(s, "-")
}

type destination struct {
	Select    string  `json:"select,omitempty" jsonschema:"auto (default) requires one match on the first matching transport in USB, Bluetooth, network order. unique requires one printer across all allowed transports."`
	USBSerial *string `json:"usbSerial,omitempty" jsonschema:"Exact USB serial from devices.usbSerials. Implies USB. Omit for a single device of the chosen model."`
	Model     string  `json:"model,omitempty" jsonschema:"Omit to infer from available printers. See list_printers for model names."`
	Transport string  `json:"transport,omitempty" jsonschema:"auto (default), bluetooth, usb or network. Explicit selectors constrain automatic matching."`
	Address   string  `json:"address,omitempty" jsonschema:"Printer IP for network or Classic Bluetooth address. Omit to select a unique candidate."`
}

func (d destination) resolve() (model, string, error) {
	m, err := parseModel(d.Model)
	if err != nil {
		return 0, "", err
	}
	if d.USBSerial != nil {
		if !validSerial(*d.USBSerial) {
			return 0, "", fmt.Errorf("invalid USB serial")
		}
		if d.Transport != "" && d.Transport != "usb" {
			return 0, "", fmt.Errorf("USB serial conflicts with %s", d.Transport)
		}
		d.Transport = "usb"
	}
	if d.Transport == "" && m != p910 && d.Address == "" {
		d.Transport = "usb"
	}
	switch d.Transport {
	case "usb":
		if d.Address != "" {
			return 0, "", fmt.Errorf("USB does not take an address")
		}
		if d.USBSerial != nil {
			return m, usbPrefix + *d.USBSerial, nil
		}
		return m, "usb", nil
	case "network":
		addr, err := networkAddress(m, d.Address)
		return m, addr, err
	case "bluetooth", "":
		if err := m.checkAddress(d.Address); err != nil {
			return 0, "", err
		}
		if d.Address == "" {
			return m, "", nil
		}
		mac, err := net.ParseMAC(d.Address)
		if err != nil || len(mac) != 6 {
			return 0, "", fmt.Errorf("expected a six-byte Bluetooth Classic address")
		}
		return m, mac.String(), nil
	default:
		return 0, "", fmt.Errorf("transport must be usb, network or bluetooth")
	}
}
