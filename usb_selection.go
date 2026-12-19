package main

import "fmt"

// Missing serials count for automatic selection but cannot match an explicit ID.
type usbSelection struct {
	want    string
	matches int
}

// Return true only for the first match, then finish scanning for duplicates
// before opening it. An explicit serial must never fall back to another unit.
func (s *usbSelection) consider(serial string) bool {
	if s.want != "" && s.want != serial {
		return false
	}
	s.matches++
	return s.matches == 1
}

func (s usbSelection) check(m model) error {
	n, want := s.matches, s.want
	switch {
	case n == 1:
		return nil
	case n == 0 && want == "":
		return fmt.Errorf("no %s connected via USB", m)
	case n == 0:
		return fmt.Errorf("no USB %s matches the specified serial", m)
	case want != "":
		return fmt.Errorf("multiple USB %s devices share the specified serial", m)
	default:
		return fmt.Errorf("multiple USB %s devices, select one with --usb-serial or usbSerial", m)
	}
}

func discoverUSB() error {
	inventory, err := usbInventory()
	if err != nil {
		return err
	}
	for i, p := range profiles {
		for _, serial := range inventory[model(i)] {
			if serial == "" {
				fmt.Printf("USB %s serial unavailable\n", p.Name)
			} else {
				fmt.Printf("USB %s serial=%q\n", p.Name, serial)
			}
		}
	}
	return nil
}
