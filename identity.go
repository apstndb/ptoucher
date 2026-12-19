package main

import "fmt"

// The PT-P910BT USB descriptor has three padding bytes. Keep every
// character of the device serial, including any further leading zeros.
func validUnit(s string) bool {
	if len(s) != 9 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z') {
			return false
		}
	}
	return true
}

func usbUnit(m model, s string) string {
	if m != p910 {
		return s
	}
	if len(s) == 12 && s[:3] == "000" && validUnit(s[3:]) {
		return s[3:]
	}
	return ""
}

func parseSerial(b []byte) (string, error) {
	if len(b) != 14 || string(b[:5]) != "\x00\x01\x00\x09\x00" || !validUnit(string(b[5:])) {
		return "", fmt.Errorf("invalid PT-P910BT serial reply")
	}
	return string(b[5:]), nil
}
