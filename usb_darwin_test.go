//go:build libusb

package main

import (
	"testing"
	"time"
)

func TestUSBCompletion(t *testing.T) {
	for _, failed := range []bool{false, true} {
		frames := [][2]byte{{0, 0}, {6, 1}, {1, 1}, {6, 0}}
		reply, err := p910.usbCompletion(func(time.Time) ([]byte, error) {
			if len(frames) == 0 {
				t.Fatal("read past idle")
			}
			b := make([]byte, 32)
			copy(b, "\x80\x20B0x0")
			b[18], b[19] = frames[0][0], frames[0][1]
			if failed && b[18] == 1 {
				b[8] = 1
			}
			frames = frames[1:]
			return b, nil
		}, func(bool) {})
		if failed && err == nil {
			t.Fatal("ignored error")
		}
		if !failed && (err != nil || len(frames) != 0 || reply[18] != 1) {
			t.Fatal(reply, err)
		}
	}
}

func TestUSBPageFlow(t *testing.T) {
	job := printJob{data: []byte("ABBCCC"), ends: []uint32{1, 3, 6}}
	for _, fail := range []bool{false, true} {
		job.timings = make([]pageTiming, 3)
		var clock time.Time
		writes, reads := 0, 0
		_, err := sendUSBPages(job, func(p []byte) error {
			if reads != writes*3 || string(p) != []string{"A", "BB", "CCC"}[writes] {
				t.Fatal("wrong page or not idle", writes, reads)
			}
			clock = clock.Add(5 * time.Millisecond)
			writes++
			return nil
		}, func(time.Time) ([]byte, error) {
			b := make([]byte, 32)
			copy(b, "\x80\x20B0x0")
			b[18], b[19] = []byte{6, 1, 6}[reads%3], []byte{1, 1, 0}[reads%3]
			clock = clock.Add(time.Second)
			reads++
			if fail && reads == 5 {
				b[8] = 1
			}
			return b, nil
		}, func() time.Time { return clock })
		if !fail {
			for _, p := range job.timings {
				if p != (pageTiming{5 * time.Millisecond, 2 * time.Second, time.Second, true}) {
					t.Fatal(p)
				}
			}
		}
		if fail && (err == nil || writes != 2) || !fail && (err != nil || writes != 3 || reads != 9) {
			t.Fatal(err, writes, reads)
		}
	}
}
