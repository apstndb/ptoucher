package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"image"
	"os"
	"time"
)

// ends holds exclusive byte offsets including the first page's initialization.
// Label widths can differ even when the input strings have equal rune counts.
type printJob struct {
	tape         tapeSpec
	model        model
	data         []byte
	ends         []uint32
	width, media byte
	raw          int
	timings      []pageTiming
	lengthDots   []int
}

type pageTiming struct {
	transfer, completionWait, readyWait time.Duration
	confirmed                           bool
}

func (p pageTiming) String() string {
	return fmt.Sprintf("transfer=%s completion_wait=%s ready_wait=%s", p.transfer, p.completionWait, p.readyWait)
}

// PackBits for one raster line. Brother specifies a literal fallback.
func pack(line []byte) []byte {
	out := make([]byte, 0, 72)
	start := 0
	for i := 0; i < len(line); {
		j := i + 1
		for j < len(line) && line[j] == line[i] {
			j++
		}
		if j-i >= 3 {
			if start < i {
				out = append(out, byte(i-start-1))
				out = append(out, line[start:i]...)
			}
			out = append(out, byte(1-(j-i)), line[i])
			start = j
		}
		i = j
	}
	if start < len(line) {
		out = append(out, byte(len(line)-start-1))
		out = append(out, line[start:]...)
	}
	if len(out) > len(line) {
		return append([]byte{byte(len(line) - 1)}, line...)
	}
	return out
}

func (m model) encodeRows(im *image.Gray, offset int, compress bool) []byte {
	var rows []byte
	line := make([]byte, m.rowBytes())
	for x := 0; x < im.Rect.Dx(); x++ {
		clear(line)
		blank := true
		for y := 0; y < im.Rect.Dy(); y++ {
			if im.GrayAt(x, y).Y == 0 {
				// Pin zero starts on the right margin side of the TZe table.
				blank = false
				pin := offset + y
				line[pin/8] |= 0x80 >> uint(pin%8)
			}
		}
		payload := line
		if compress {
			if blank {
				rows = append(rows, 'Z')
				continue
			}
			payload = pack(payload)
		}
		rows = append(rows, profiles[m].rowCommand, byte(len(payload)), 0)
		rows = append(rows, payload...)
	}
	return rows
}

// Brother Raster Command Reference, sections 2 and 4.
func encodeGroup(r renderer, o printOptions) (printJob, error) {
	p := profiles[o.model]
	// Brother specifies 100 invalidation bytes for the smaller head,
	// 200 for the larger head. Only the latter marks a last page with 2.
	invalidate := 100
	if p.DPI == 360 {
		invalidate = 200
	}
	data := append(make([]byte, invalidate), 27, '@')
	raw := len(data)
	margin, _, err := o.dimensions()
	if err != nil {
		return printJob{}, err
	}
	var ends []uint32
	var lengthDots []int
	total := len(o.labels) * o.copies
	for index, text := range o.labels {
		im, err := r.render(text)
		if err != nil {
			return printJob{}, fmt.Errorf("label %d: %w", index+1, err)
		}
		rows := o.model.encodeRows(im, o.model.geometry()[r.width].offset, o.compress)
		for range o.copies {
			i := len(ends)
			start := len(data)
			data = append(data, 27, 'i', 'a', 1)
			if p.notify {
				mode := byte(0)
				if isNetwork(o.addr) {
					mode = 1
				}
				data = append(data, 27, 'i', '!', mode)
			}
			data = append(data, 27, 'i', 'z', 0x84, 0, r.width, 0)
			data = binary.LittleEndian.AppendUint32(data, uint32(im.Rect.Dx()))
			page, end := byte(1), byte(0x0c)
			if i == 0 {
				page = 0
			}
			if i == total-1 {
				end = 0x1a
				if p.DPI == 360 {
					page = 2
				}
			}
			auto, interval, advanced := byte(0x40), byte(1), byte(8)
			if o.halfCut {
				auto, interval = 0, 0
				advanced |= 4
			}
			if o.cutEvery > 0 {
				auto, interval = 64, byte(o.cutEvery)
			}
			if o.special {
				auto, interval, advanced = 0, 0, 0x18
			}
			if o.mirror {
				auto |= 128
			}
			mode := byte(0)
			if o.compress {
				mode = 2
			}
			if o.noFinalCut {
				// Clear "no chain" independently of the half-cut bit.
				advanced &^= 8
			}
			data = append(data, page, 0, 27, 'i', 'M', auto)
			if p.MaxInterval > 0 && (interval > 0 || p.DPI == 360) {
				data = append(data, 27, 'i', 'A', interval)
			}
			data = append(data, 27, 'i', 'K', advanced, 27, 'i', 'd', byte(margin), byte(margin>>8), 'M', mode)
			raw += len(data) - start + 1 + (3+o.model.rowBytes())*im.Rect.Dx()
			data = append(data, rows...)
			data = append(data, end)
			ends = append(ends, uint32(len(data)))
			lengthDots = append(lengthDots, im.Rect.Dx()+2*margin)
		}
	}
	return printJob{tape: o.tape, model: o.model, data: data, ends: ends, lengthDots: lengthDots, raw: raw, width: r.width, media: o.media}, nil
}

// cutAfter uses one-based page numbers within a printer job.
func (o printOptions) cutAfter(page, pages int, lastJob bool) string {
	if o.special || (lastJob && page == pages && o.noFinalCut) {
		return "none"
	}
	if page == pages || (o.cutEvery > 0 && page%o.cutEvery == 0) || (o.cutEvery == 0 && !o.halfCut) {
		return "full"
	}
	if o.halfCut {
		return "half"
	}
	return "none"
}

// Check actual full cuts after copy expansion, including the interval reset
// at each separator. The final page has an independent finish action, so
// a shorter final run needs no extra job.
func (o printOptions) regularCutInterval() int {
	if len(o.cutBefore) == 0 {
		return 0
	}
	interval, lastCut, start := 0, 0, 0
	for group := 0; group <= len(o.cutBefore); group++ {
		last := group == len(o.cutBefore)
		end := len(o.labels) * o.copies
		if !last {
			end = o.cutBefore[group] * o.copies
		}
		for page := start + 1; page <= end; page++ {
			if o.cutAfter(page-start, end-start, last) != "full" {
				continue
			}
			if interval == 0 {
				interval = page
			}
			if last && page == end && page-lastCut < interval {
				return interval
			}
			if page-lastCut != interval {
				return 0
			}
			lastCut = page
		}
		start = end
	}
	if start-lastCut > interval {
		return 0
	}
	return interval
}

// Prepare every job before sending any bytes.
func prepareJobs(o printOptions) ([]printJob, error) {
	if err := o.checkProfile(); err != nil {
		return nil, err
	}
	r, err := newRenderer(o.settings)
	if err != nil {
		return nil, err
	}

	var jobs []printJob
	start := 0
	for i := 0; i <= len(o.cutBefore); i++ {
		end := len(o.labels)
		if i < len(o.cutBefore) {
			end = o.cutBefore[i]
		}
		group := o
		group.labels = o.labels[start:end]
		group.noFinalCut = o.noFinalCut && end == len(o.labels)
		job, err := encodeGroup(r, group)
		if err != nil {
			return nil, fmt.Errorf("group %d: %w", len(jobs)+1, err)
		}
		jobs = append(jobs, job)
		start = end
	}
	return jobs, nil
}

// The sender is valid only inside the callback, while its transport is open.
// more asks Bluetooth to wait for the receive phase across job boundaries.
type sendGroup func(job printJob, more bool) ([]byte, error)
type usePrinter func(status []byte, serial string, send sendGroup) error

func printLabels(o printOptions) error {
	if !o.dryRun && (o.offlineOnly || o.addr == "") {
		return fmt.Errorf("unresolved printer")
	}
	return runBatch(o, o.model.withPrinter)
}

func runBatch(o printOptions, connect func(string, usePrinter) error) error {
	if o.dryRun {
		return prepareAndSend(o, nil)
	}
	if err := o.model.checkLive(o.addr); err != nil {
		return err
	}
	if isNetwork(o.addr) {
		return prepareAndSend(o, nil)
	}
	return connect(o.addr, func(frame []byte, _ string, send sendGroup) error {
		if err := o.selectMedia(frame); err != nil {
			return err
		}
		return prepareAndSend(o, send)
	})
}

func prepareAndSend(o printOptions, send sendGroup) error {
	start := time.Now()
	jobs, err := prepareJobs(o)
	if err != nil {
		return err
	}
	actual, raw := 0, 0
	for _, j := range jobs {
		actual += len(j.data)
		raw += j.raw
	}
	transport, compression := "bluetooth", "raw"
	if isUSB(o.addr) {
		transport = "usb"
	} else if isNetwork(o.addr) {
		transport = "network"
	}
	if o.compress {
		compression = "packbits"
	}
	if o.model != p910 || o.dryRun {
		fmt.Fprintf(os.Stderr, "model=%s (%s) ", o.model, profiles[o.model].Transports.forAddress(o.addr))
	}
	fmt.Fprintf(os.Stderr, "transport=%s compression=%s width=%s encoded=%d raw=%d prepare=%s\n", transport, compression, widthName(jobs[0].width), actual, raw, time.Since(start))
	if o.dryRun {
		if o.tape != (tapeSpec{}) {
			fmt.Fprintf(os.Stderr, "required tape: %s\n", o.tape)
		}
		if o.offlineOnly {
			fmt.Fprintln(os.Stderr, "Offline estimate only. Destination not verified.")
		}
		if o.addr != "" && !isUSB(o.addr) {
			fmt.Fprintf(os.Stderr, "address=%s\n", o.addr)
		}
		if serial := usbSerial(o.addr); serial != "" {
			fmt.Fprintf(os.Stderr, "usb-serial=%q\n", serial)
		}
		if o.width == 0 {
			fmt.Fprintln(os.Stderr, defaultWidthNotice)
		}
		if o.needsMediaConfirmation() && !o.allowUnverifiedMedia {
			fmt.Fprintln(os.Stderr, mediaNotice)
		}
		tape := estimateTape(jobs)
		fmt.Fprintf(os.Stderr, "nominal=%.2fmm estimated-lead=%.2fmm estimated-tape=%.2fmm efficiency=%.1f%%\n",
			tape.NominalMM, tape.EstimatedLeadMM, tape.EstimatedTapeMM, tape.EfficiencyPercent)
		interval := o.cutEvery
		if interval == 0 && !o.halfCut && !o.special && profiles[o.model].MaxInterval > 0 {
			interval = 1
		}
		fmt.Fprintf(os.Stderr, "jobs=%d cut-every=%d\n", len(jobs), interval)
		page := 0
		for index, job := range jobs {
			for i := range job.ends {
				cut := o.cutAfter(i+1, len(job.ends), index+1 == len(jobs))
				fmt.Printf("%d  %q  cut=%s\n", page+1, o.labels[page/o.copies], cut)
				page++
			}
		}
		return nil
	}
	if isNetwork(o.addr) {
		result, err := submitNetwork(context.Background(), o, jobs)
		if err == nil {
			fmt.Printf("%s submitted=%d transfer=%s completion=unknown\n", o.model, result.Submitted, time.Duration(result.TransferUS)*time.Microsecond)
		}
		return err
	}
	start = time.Now()
	defer func() { fmt.Fprintf(os.Stderr, "send+wait=%s\n", time.Since(start)) }()
	if err := sendJobs(jobs, send); err != nil {
		return err
	}
	fmt.Printf("%s: printing completed\n", o.model)
	return nil
}

func sendJobs(jobs []printJob, send sendGroup) error {
	var total pageTiming
	for i, job := range jobs {
		jobs[i].timings = make([]pageTiming, len(job.ends))
		job.timings = jobs[i].timings
		more := i+1 < len(jobs)
		reply, err := send(job, more)
		var start uint32
		for page, t := range job.timings {
			if !t.confirmed {
				break
			}
			fmt.Fprintf(os.Stderr, "group=%d page=%d bytes=%d %s\n", i+1, page+1, job.ends[page]-start, t)
			total.transfer += t.transfer
			total.completionWait += t.completionWait
			total.readyWait += t.readyWait
			start = job.ends[page]
		}
		if err != nil {
			return fmt.Errorf("group %d/%d: %w", i+1, len(jobs), err)
		}
		if !job.model.matches(reply) || reply[18] != 1 || reply[7]|reply[8]|reply[9] != 0 {
			return fmt.Errorf("group %d/%d completion unconfirmed: % x", i+1, len(jobs), reply)
		}
		if more {
			if err := job.tape.check(reply); err != nil {
				return fmt.Errorf("media changed after group %d: %w", i+1, err)
			}
		}
		if more && (reply[10] != job.width || reply[11] != job.media || reply[24] == 0xf0 || reply[24] == 0xff) {
			return fmt.Errorf("media changed after group %d, stopping before next group", i+1)
		}
	}
	fmt.Fprintf(os.Stderr, "total %s\n", total)
	return nil
}
