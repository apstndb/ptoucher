//go:build !libusb

package main

import "fmt"

const usbEnabled = false

func (m model) withUSB(serial string, use usePrinter) error {
	return fmt.Errorf("USB requires libusb and pkg-config: go run -tags libusb . status --usb")
}

func usbInventory() (map[model][]string, error) { return nil, errUSBDisabled }
