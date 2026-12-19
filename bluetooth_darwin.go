package main

/*
#cgo LDFLAGS: -framework Foundation -framework IOBluetooth -framework CoreBluetooth
#include <stdlib.h>
#include <stdint.h>
int scan(int includeBLE);
char *pairedAddresses(const char *model);
#include "timing_darwin.h"
*/
import "C"
import (
	"fmt"
	"net"
	"os"
	"strings"
	"time"
	"unsafe"
)

func discover(ble bool) error {
	var includeBLE C.int
	if ble {
		includeBLE = 1
	}
	if C.scan(includeBLE) != 0 {
		return fmt.Errorf("incomplete scan")
	}
	return nil
}

func (m model) withPrinter(addr string, use usePrinter) error {
	if err := m.checkLive(addr); err != nil {
		return err
	}
	if m != p910 {
		fmt.Fprintf(os.Stderr, "%s (experimental)\n", m)
	}
	var mac net.HardwareAddr
	if !isUSB(addr) {
		var err error
		mac, err = net.ParseMAC(addr)
		if err != nil || len(mac) != 6 {
			return fmt.Errorf("expected a six-byte Classic address from discover")
		}
		addr = mac.String()
	}
	var locks deviceLocks
	defer locks.close()
	if err := locks.begin(printerLockPath, m, addr); err != nil {
		return err
	}
	if isUSB(addr) {
		return m.withUSB(usbSerial(addr), use)
	}
	if err := waitAfterUSB(m); err != nil {
		return err
	}
	return m.withBluetooth(mac, &locks, use)
}

func (m model) withBluetooth(mac net.HardwareAddr, locks *deviceLocks, use usePrinter) error {
	a := C.CString(strings.ReplaceAll(mac.String(), ":", "-"))
	defer C.free(unsafe.Pointer(a))
	name := C.CString(m.String()[3:])
	defer C.free(unsafe.Pointer(name))
	var session unsafe.Pointer
	frame := make([]byte, 32)
	// See DESIGN.md. Only an open failure before any writes can be retried.
	code := C.ptOpen(a, name, &session, unsafe.Pointer(&frame[0]))
	if code == 3 {
		time.Sleep(time.Second)
		code = C.ptOpen(a, name, &session, unsafe.Pointer(&frame[0]))
	}
	if code != 0 {
		return bluetoothError(code, frame)
	}
	defer C.ptClose(session)
	if !m.matches(frame) {
		return fmt.Errorf("unexpected %s status: % x", m, frame)
	}
	var serial string
	if m == p910 && idleStatus(frame) {
		var buf [14]byte
		if C.ptSerial(session, unsafe.Pointer(&buf[0])) != 0 {
			return fmt.Errorf("PT-P910BT serial query failed")
		}
		var err error
		serial, err = parseSerial(buf[:])
		if err != nil {
			return err
		}
		if err = localIdentityCache().observe(candidate{m, mac.String()}, serial, time.Now()); err != nil {
			return err
		}
		if err = locks.pin(m, serial); err != nil {
			return err
		}
	}
	return use(frame, serial, func(job printJob, more bool) ([]byte, error) {
		reply := make([]byte, 32)
		samples := make([]C.PTPageTiming, len(job.ends))
		data := (*C.uint8_t)(unsafe.Pointer(unsafe.SliceData(job.data)))
		ends := (*C.uint32_t)(unsafe.Pointer(unsafe.SliceData(job.ends)))
		code := C.ptSend(session, unsafe.Pointer(&reply[0]), data, C.size_t(len(job.data)),
			ends, C.int(len(job.ends)), C.bool(more), unsafe.SliceData(samples))
		for i, t := range samples {
			job.timings[i] = pageTiming{time.Duration(t.transfer), time.Duration(t.completionWait), time.Duration(t.readyWait), bool(t.confirmed)}
		}
		if code != 0 {
			return nil, bluetoothError(code, reply)
		}
		return reply, nil
	})
}

func bluetoothError(code C.int, reply []byte) error {
	reasons := [...]string{"", "selected printer name not found", "no cached SPP service", "RFCOMM open failed", "status write failed", "incomplete status reply", "RFCOMM channel closed before group", "job write failed, check printer before retrying", "printer error or completion timeout, check printer before retrying"}
	if code <= 0 || int(code) >= len(reasons) {
		return fmt.Errorf("unknown Bluetooth error %d, check printer before retrying", code)
	}
	return fmt.Errorf("%s%s", reasons[code], details(reply))
}

func (m model) pairedAddresses() []string {
	name := C.CString(m.String()[3:])
	defer C.free(unsafe.Pointer(name))
	addresses := C.pairedAddresses(name)
	defer C.free(unsafe.Pointer(addresses))
	return strings.Fields(C.GoString(addresses))
}
