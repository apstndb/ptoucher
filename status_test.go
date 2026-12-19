package main

import (
	"strings"
	"testing"
)

func TestDecodeStatus(t *testing.T) {
	b := make([]byte, 32)
	copy(b, []byte{0x80, 32, 'B', '0', 0x78, '0'})
	for width, want := range map[byte]string{0: "none", 4: "3.5mm", 24: "24mm", 36: "36mm"} {
		b[10] = width
		line, err := decodeStatus(b)
		if err != nil || !strings.Contains(line, "tape="+want+" ") {
			t.Errorf("%d: %s %v", width, line, err)
		}
	}
	b[18], b[8] = 2, 1
	if line, err := decodeStatus(b); err != nil || !strings.Contains(line, "errors=01/00") {
		t.Fatal(line, err)
	}
	for _, n := range []int{0, 31} {
		if _, err := decodeStatus(b[:n]); err == nil {
			t.Fatal("accepted truncated frame")
		}
	}
	for _, i := range []int{0, 1, 4, 18} {
		bad := append([]byte(nil), b...)
		bad[i] = 0xff
		if _, err := decodeStatus(bad); err == nil {
			t.Errorf("accepted bad byte at %d", i)
		}
	}
}
func TestRejectBLEIdentifier(t *testing.T) {
	if err := run([]string{"status", "--bluetooth", "00112233-4455-6677-8899-aabbccddeeff"}); err == nil {
		t.Fatal("accepted BLE identifier")
	}
}

func TestPrinterReply(t *testing.T) {
	b := []byte{0x80, 0x20, 0x42, 0x30, 0x78, 0x30, 0x20, 0, 0, 0, 9, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 8, 0, 0, 0, 0, 0, 0}
	line, err := decodeStatus(b)
	if err != nil || line != "PT-P910BT tape=9mm media=laminated background=white text=black battery=full errors=00/00 extended=00 status=00" {
		t.Fatal(line, err)
	}
}
