//go:build libusb

package main

/*
#cgo pkg-config: libusb-1.0
#include <libusb.h>

// libusb 1.0.30 can fetch the cached serial before opening the device.
// Older versions may need a temporary handle for the standard descriptor.
static int readSerial(libusb_device *dev, unsigned char index, char *buf, int size) {
#if LIBUSB_API_VERSION >= 0x0100010C
    int n = libusb_get_device_string(dev, LIBUSB_DEVICE_STRING_SERIAL_NUMBER, buf, size);
    if (n > 1) return n - 1; // length includes the terminator
#endif
    if (!index) return 0;
    libusb_device_handle *h;
    int rc = libusb_open(dev, &h);
    if (rc) return rc;
    rc = libusb_get_string_descriptor_ascii(h, index, (unsigned char *)buf, size);
    libusb_close(h);
    // ASCII conversion replaces unrepresentable characters with '?'.
    // Do not offer a lossy identifier for selection.
    for (int i=0; i<rc; i++) if (buf[i]=='?') return 0;
    return rc;
}

// Brother Raster Command Reference, Appendix A. Never reset, reconfigure
// or detach a system driver. Only open the selected printer interface.
static int openPrinter(libusb_device *match, libusb_device_handle **handle) {
    int rc;
    struct libusb_config_descriptor *cfg;
    rc = libusb_get_active_config_descriptor(match, &cfg);
    if (rc) return rc;
    rc = LIBUSB_ERROR_NOT_SUPPORTED;
    if (cfg->bNumInterfaces == 1 && cfg->interface[0].num_altsetting == 1) {
        const struct libusb_interface_descriptor *iface = cfg->interface[0].altsetting;
        int in = 0, out = 0;
        for (int i = 0; i < iface->bNumEndpoints; i++) {
            const struct libusb_endpoint_descriptor *ep = iface->endpoint+i;
            if ((ep->bmAttributes & 3) != LIBUSB_TRANSFER_TYPE_BULK || ep->wMaxPacketSize != 64) continue;
            in |= ep->bEndpointAddress == 0x81;
            out |= ep->bEndpointAddress == 0x02;
        }
        if (iface->bInterfaceNumber == 0 && iface->bInterfaceClass == LIBUSB_CLASS_PRINTER &&
            iface->bInterfaceSubClass == 1 && iface->bInterfaceProtocol == 2 && in && out)
            rc = libusb_open(match, handle);
    }
    libusb_free_config_descriptor(cfg);
    return rc;
}
*/
import "C"

import (
	"fmt"
	"os"
	"time"
	"unsafe"
)

const usbEnabled = true

func usbError(stage string, rc C.int) error {
	return fmt.Errorf("USB %s: %s", stage, C.GoString(C.libusb_error_name(rc)))
}

// Keep the selected device reference alive until libusb_open succeeds.
// Never resolve a serial into an index and then enumerate again.
func walkUSB(ctx *C.libusb_context, filter *model, readSerials bool, visit func(model, string, *C.libusb_device)) error {
	var list **C.libusb_device
	n := C.libusb_get_device_list(ctx, &list)
	if n < 0 {
		return usbError("list", C.int(n))
	}
	defer C.libusb_free_device_list(list, 1)
	for _, dev := range unsafe.Slice(list, int(n)) {
		var desc C.struct_libusb_device_descriptor
		if C.libusb_get_device_descriptor(dev, &desc) != 0 || desc.idVendor != 0x04f9 {
			continue
		}
		for i, p := range profiles {
			m := model(i)
			if (filter != nil && *filter != m) || uint16(desc.idProduct) != p.PID {
				continue
			}
			var serial string
			if readSerials {
				var buf [512]C.char
				size := C.readSerial(dev, desc.iSerialNumber, &buf[0], C.int(len(buf)))
				if size > 0 && int(size) < len(buf) {
					s := C.GoStringN(&buf[0], size)
					if validSerial(s) {
						serial = s
					}
				}
			}
			visit(m, serial, dev)
			break
		}
	}
	return nil
}

func (m model) withUSB(serial string, use usePrinter) error {
	var ctx *C.libusb_context
	if rc := C.libusb_init(&ctx); rc != 0 {
		return usbError("init", rc)
	}
	defer C.libusb_exit(ctx)
	selection := usbSelection{want: serial}
	var selected *C.libusb_device
	err := walkUSB(ctx, &m, serial != "", func(_ model, s string, dev *C.libusb_device) {
		if selection.consider(s) {
			selected = C.libusb_ref_device(dev)
		}
	})
	if selected != nil {
		defer C.libusb_unref_device(selected)
	}
	if err != nil {
		return err
	}
	if err := selection.check(m); err != nil {
		return err
	}
	var h *C.libusb_device_handle
	if rc := C.openPrinter(selected, &h); rc != 0 {
		return usbError("open "+m.String(), rc)
	}
	defer func() {
		C.libusb_close(h)
		if profiles[m].Transports.Bluetooth.live() {
			if err := recordUSBClose(printerLockPath, m); err != nil {
				// Never turn a completed print into a retryable error.
				fmt.Fprintf(os.Stderr, "cannot record USB close time: %v. Wait five seconds before Bluetooth access.\n", err)
			}
		}
	}()
	if rc := C.libusb_claim_interface(h, 0); rc != 0 {
		return usbError("claim interface 0", rc)
	}
	defer C.libusb_release_interface(h, 0)
	fmt.Fprintf(os.Stderr, "USB 04f9:%04x interface=0 class=07/01/02 bulk OUT=02 IN=81 packet=64\n", profiles[m].PID)
	// DESIGN.md: only request status on an idle printer.
	request := [3]byte{0x1b, 0x69, 0x53}
	var n C.int
	if rc := C.libusb_bulk_transfer(h, 2, (*C.uchar)(unsafe.Pointer(&request[0])), 3, &n, 3000); rc != 0 {
		return usbError("write", rc)
	}
	if n != 3 {
		return fmt.Errorf("USB status request wrote %d/3 bytes", n)
	}
	read := usbReader{h: h}
	frame, err := read.next(time.Now().Add(5 * time.Second))
	if err != nil {
		return err
	}
	if !m.matches(frame) {
		return fmt.Errorf("unexpected %s status: % x", m, frame)
	}
	next := func(deadline time.Time) ([]byte, error) {
		f, err := read.next(deadline)
		if err == nil && (!m.matches(f) || f[4] != frame[4]) {
			return nil, fmt.Errorf("USB model changed during session")
		}
		return f, err
	}
	return use(frame, usbUnit(m, serial), func(job printJob, _ bool) ([]byte, error) {
		if job.model != m {
			return nil, fmt.Errorf("wrong printer profile")
		}
		if len(read.pending) != 0 {
			return nil, fmt.Errorf("USB unexpected pending status before group")
		}
		return sendUSBPages(job, func(page []byte) error {
			// A short transfer may already have started the print. Never replay it.
			rc := C.libusb_bulk_transfer(h, 2, (*C.uchar)(unsafe.Pointer(&page[0])), C.int(len(page)), &n, 30000)
			if rc != 0 {
				return usbError("print", rc)
			}
			if int(n) != len(page) {
				return fmt.Errorf("USB print wrote %d/%d bytes", n, len(page))
			}
			return nil
		}, next, time.Now)
	})
}

func sendUSBPages(job printJob, write func([]byte) error, next func(time.Time) ([]byte, error), now func() time.Time) ([]byte, error) {
	var start uint32
	var reply []byte
	for i, end := range job.ends {
		before := now()
		err := write(job.data[start:end])
		sent := now()
		sample := pageTiming{transfer: sent.Sub(before)}
		if err == nil {
			reply, err = job.model.usbCompletion(next, func(done bool) {
				elapsed := now().Sub(sent)
				if done {
					sample.completionWait = elapsed
				} else {
					sample.readyWait = elapsed - sample.completionWait
				}
			})
		}
		if err != nil {
			return nil, fmt.Errorf("USB page %d/%d, check printer before retrying: %w", i+1, len(job.ends), err)
		}
		sample.confirmed = true
		job.timings[i] = sample
		fmt.Fprintf(os.Stderr, "completed %d/%d\n", i+1, len(job.ends))
		start = end
	}
	return reply, nil
}

func (m model) usbCompletion(next func(time.Time) ([]byte, error), mark func(completed bool)) ([]byte, error) {
	deadline := time.Now().Add(30 * time.Second)
	var completed []byte
	for {
		f, err := next(deadline)
		if err != nil {
			return nil, err
		}
		if !m.matches(f) {
			return nil, fmt.Errorf("invalid %s USB status: % x", m, f)
		}
		fmt.Fprintf(os.Stderr, "USB status=%02x phase=%02x errors=%02x/%02x/%02x%s\n", f[18], f[19], f[7], f[8], f[9], details(f))
		if f[7]|f[8]|f[9] != 0 {
			return nil, fmt.Errorf("invalid or error USB status%s: % x", details(f), f)
		}
		// A delayed status reply (00) can precede the printing phase.
		// Consume the final receive phase too, so it cannot leak into the next job.
		switch f[18] {
		case 0, 5:
			continue
		case 1:
			mark(true)
			completed = f
		case 6:
			if completed != nil && f[19] == 0 {
				mark(false)
				return completed, nil
			}
		default:
			return nil, fmt.Errorf("unexpected USB status: % x", f)
		}
	}
}

type usbReader struct {
	h       *C.libusb_device_handle
	pending []byte
}

// Keep coalesced notifications and tolerate zero-length transfers under
// one deadline without issuing another status request during printing.
func (r *usbReader) next(deadline time.Time) ([]byte, error) {
	var n C.int
	var buf [64]byte
	for len(r.pending) < 32 {
		left := time.Until(deadline).Milliseconds()
		if left < 1 {
			return nil, fmt.Errorf("USB status timeout (%d/32 bytes)", len(r.pending))
		}
		if rc := C.libusb_bulk_transfer(r.h, 0x81, (*C.uchar)(unsafe.Pointer(&buf[0])), 64, &n, C.uint(left)); rc != 0 {
			return nil, usbError("read", rc)
		}
		if n == 0 {
			time.Sleep(10 * time.Millisecond)
			continue
		}
		r.pending = append(r.pending, buf[:n]...)
	}
	frame := r.pending[:32]
	r.pending = r.pending[32:]
	return frame, nil
}

func usbInventory() (map[model][]string, error) {
	out := make(map[model][]string)
	err := withInventoryLock(func() error {
		var ctx *C.libusb_context
		if rc := C.libusb_init(&ctx); rc != 0 {
			return usbError("init", rc)
		}
		defer C.libusb_exit(ctx)
		return walkUSB(ctx, nil, true, func(m model, s string, _ *C.libusb_device) {
			out[m] = append(out[m], s)
		})
	})
	return out, err
}
