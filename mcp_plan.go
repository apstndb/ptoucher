package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"strconv"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type labelInput struct {
	Text         string `json:"text" jsonschema:"Literal text or QR/Code 128 data. For image format supply base64 PNG or JPEG bytes, never a filename."`
	Copies       *int   `json:"copies,omitempty" jsonschema:"Positive count, default 1. At most 99 pages per batch."`
	FullCutAfter bool   `json:"fullCutAfter,omitempty" jsonschema:"Force a full cut before the next label entry"`
}

type cutInput struct {
	BetweenCopies string `json:"betweenCopies,omitempty" jsonschema:"half or full (default full)"`
	BetweenLabels string `json:"betweenLabels,omitempty" jsonschema:"half or full (default full) between entries"`
	Final         string `json:"final,omitempty" jsonschema:"full (default) or none"`
}

type batchInput struct {
	tapeSpec
	MatchTape bool `json:"matchTape,omitempty" jsonschema:"Query idle candidates for all explicit tape conditions, including widthMm. Rechecked before submission."`
	AutoWidth bool `json:"autoWidth,omitempty" jsonschema:"Read the installed width from one selected idle printer and pin it for submission. Omit widthMm and offline."`
	Offline   bool `json:"offline,omitempty" jsonschema:"Skip inventory and render only. No usable plan ID."`
	destination
	Labels               []labelInput `json:"labels" jsonschema:"Ordered literal entries. Copies stay together."`
	Cut                  cutInput     `json:"cut,omitempty"`
	Format               string       `json:"format,omitempty" jsonschema:"text (default), qr, barcode (Code 128), or image (base64 PNG/JPEG)"`
	WidthMM              float64      `json:"widthMm,omitempty" jsonschema:"3.5, 6, 9 (default), 12, 18, 24 or 36. Network requires widthMm or autoWidth with status support. Must match the cassette at print time."`
	MarginMM             *float64     `json:"marginMm,omitempty" jsonschema:"Feed margin at each end in mm"`
	LengthMM             float64      `json:"lengthMm,omitempty" jsonschema:"Fixed length including margins, 0 for automatic"`
	FontSize             int          `json:"fontSize,omitempty" jsonschema:"Font size in dots, 0 for automatic"`
	Rotate               int          `json:"rotate,omitempty" jsonschema:"Clockwise degrees 0, 90, 180 or 270"`
	Frame                bool         `json:"frame,omitempty"`
	Mirror               bool         `json:"mirror,omitempty"`
	Invert               bool         `json:"invert,omitempty"`
	Dither               bool         `json:"dither,omitempty"`
	Vertical             bool         `json:"vertical,omitempty"`
	Compress             *bool        `json:"compress,omitempty" jsonschema:"Defaults to true on Bluetooth and false on USB and network"`
	AllowUnverifiedMedia bool         `json:"allowUnverifiedMedia,omitempty" jsonschema:"PT-E550W network only. Confirm that the printer is idle with the correct standard tape."`
	SpecialTape          bool         `json:"specialTape,omitempty" jsonschema:"Disable all cuts for fabric or satin. Omit cut settings."`
}

func millimeters(w byte) float64 {
	if w == 4 {
		return 3.5
	}
	return float64(w)
}

func (s *printerMCP) options(ctx context.Context, in batchInput) (printOptions, error) {
	var err error
	if in.AutoWidth && (in.WidthMM != 0 || in.Offline || s.inventory == nil) {
		return printOptions{}, fmt.Errorf("autoWidth requires live inventory and cannot be combined with widthMm or offline")
	}
	sel := s.selector(ctx)
	sel.autoWidth = in.AutoWidth
	if err := in.tapeSpec.normalize(); err != nil {
		return printOptions{}, err
	}
	if err := sel.configureTape(in.tapeSpec, in.WidthMM, in.MatchTape, in.Offline); err != nil {
		return printOptions{}, err
	}

	if in.Offline {
		in.destination, err = in.destination.normalize()
	} else if s.inventory != nil {
		in.destination, in.Offline, err = sel.selectPrinter(in.destination, true)
	}
	if err != nil {
		return printOptions{}, err
	}
	if in.WidthMM == 0 && (in.Transport != "network" || in.AutoWidth) {
		in.WidthMM = millimeters(sel.detected)
	}
	return in.options()
}

func (in batchInput) options() (printOptions, error) {
	var o printOptions
	m, addr, err := in.resolve()
	if err != nil {
		return o, err
	}
	o.tape = in.tapeSpec
	o.model = m
	o.offlineOnly = in.Offline
	o.allowUnverifiedMedia = in.AllowUnverifiedMedia
	o.addr = addr
	if isNetwork(addr) && in.WidthMM == 0 {
		return o, fmt.Errorf("network requires widthMm or autoWidth with status support")
	}
	o.compress = !isUSB(addr) && !isNetwork(addr)
	if in.Compress != nil {
		o.compress = *in.Compress
	}
	o.width = 9
	if in.WidthMM != 0 {
		o.width = 0
		for w := range m.geometry() {
			if millimeters(w) == in.WidthMM {
				o.width = w
			}
		}
		if o.width == 0 {
			return o, fmt.Errorf("unsupported tape width")
		}
	}
	if in.LengthMM != 0 {
		o.length = strconv.FormatFloat(in.LengthMM, 'f', -1, 64)
	}
	if in.MarginMM != nil {
		o.margin = strconv.FormatFloat(*in.MarginMM, 'f', -1, 64)
	}
	if _, _, err := o.dimensions(); err != nil {
		return o, err
	}
	if in.Rotate < 0 || in.Rotate > 270 || in.Rotate%90 != 0 {
		return o, fmt.Errorf("invalid rotation")
	}
	if in.FontSize < 0 || in.FontSize > maxDots {
		return o, fmt.Errorf("invalid font size")
	}
	o.size, o.rotate, o.frame, o.mirror = in.FontSize, in.Rotate, in.Frame, in.Mirror
	o.invert, o.dither, o.vertical = in.Invert, in.Dither, in.Vertical
	switch in.Format {
	case "", "text":
	case "qr":
		o.qr = true
	case "barcode":
		o.barcode = true
	case "image":
		o.image, o.inlineImage = true, true
	default:
		return o, fmt.Errorf("unsupported format")
	}
	if (o.image || o.qr || o.barcode) && (o.vertical || o.size != 0) {
		return o, fmt.Errorf("font and vertical options require text")
	}
	o.special = in.SpecialTape
	if o.special && in.Cut != (cutInput{}) {
		return o, fmt.Errorf("omit cut options for special tape")
	}
	for _, v := range []string{in.Cut.BetweenCopies, in.Cut.BetweenLabels} {
		if v != "" && v != "half" && v != "full" {
			return o, fmt.Errorf("intermediate cuts must be half or full")
		}
	}
	if v := in.Cut.Final; v != "" && v != "full" && v != "none" {
		return o, fmt.Errorf("final cut must be full or none")
	}
	o.noFinalCut = in.Cut.Final == "none"
	o.halfCut = in.Cut.BetweenCopies == "half" || in.Cut.BetweenLabels == "half"
	if len(in.Labels) == 0 {
		return o, fmt.Errorf("supply at least one label")
	}
	// Expand copies into literal pages. CLI option and separator parsing would
	// reinterpret label data such as "usb", "::" or "--help".
	o.copies = 1
	for i, l := range in.Labels {
		n := 1
		if l.Copies != nil {
			n = *l.Copies
		}
		if n < 1 || n > 99-len(o.labels) {
			return o, fmt.Errorf("expected 1-99 pages in total")
		}
		if l.FullCutAfter && (o.special || i == len(in.Labels)-1) {
			return o, fmt.Errorf("fullCutAfter requires a following entry and cuttable tape")
		}
		if o.image && (len(l.Text) == 0 || len(l.Text) > 4<<20) {
			return o, fmt.Errorf("expected base64 image up to 4 MiB encoded")
		}
		for j := 0; j < n; j++ {
			full := in.Cut.BetweenCopies != "half"
			if j == 0 && i > 0 {
				full = in.Labels[i-1].FullCutAfter || in.Cut.BetweenLabels != "half"
			}
			if o.halfCut && len(o.labels) > 0 && full {
				o.cutBefore = append(o.cutBefore, len(o.labels))
			}
			o.labels = append(o.labels, l.Text)
		}
	}
	if err := o.checkProfile(); err != nil {
		return o, err
	}
	if interval := o.regularCutInterval(); interval > 0 && interval <= profiles[m].MaxInterval {
		o.cutEvery = interval
		o.cutBefore = nil
	}
	return o, nil
}

type printPlan struct {
	id      string
	created time.Time
	opts    printOptions
	jobs    []printJob
}

type plannedPage struct {
	Page     int     `json:"page"`
	Label    int     `json:"label" jsonschema:"One-based input entry index"`
	Cut      string  `json:"cut"`
	LengthMM float64 `json:"lengthMm"`
}

type planResult struct {
	tapeSpec
	USBSerial    string  `json:"usbSerial,omitempty"`
	WidthSource  string  `json:"widthSource" jsonschema:"explicit, detected, or default."`
	NetworkNote  string  `json:"networkNote,omitempty"`
	Model        string  `json:"model"`
	Experimental bool    `json:"experimental"`
	OfflineOnly  bool    `json:"offlineOnly"`
	PlanID       string  `json:"planId"`
	Transport    string  `json:"transport"`
	Address      string  `json:"address,omitempty"`
	WidthMM      float64 `json:"widthMm"`
	Compressed   bool    `json:"compressed"`
	Jobs         int     `json:"jobs"`
	CutEvery     int     `json:"cutEvery"`
	EncodedBytes int     `json:"encodedBytes"`
	RawBytes     int     `json:"rawBytes"`
	TapeEstimate
	Pages []plannedPage `json:"pages"`
}

func (s *printerMCP) plan(ctx context.Context, in batchInput) (*mcp.CallToolResult, planResult, error) {
	var out planResult
	o, err := s.options(ctx, in)
	if err != nil {
		return nil, out, err
	}
	jobs, err := prepareJobs(o)
	if err != nil {
		return nil, out, err
	}
	if err := ctx.Err(); err != nil {
		return nil, out, err
	}
	status := profiles[o.model].Transports.forAddress(o.addr)
	out = planResult{
		tapeSpec: o.tape, TapeEstimate: estimateTape(jobs),
		Model: o.model.String(), Experimental: status != verified, OfflineOnly: o.offlineOnly || status == offlineOnly,
		Transport: "bluetooth", Address: o.addr, WidthMM: millimeters(o.width),
		Compressed: o.compress, Jobs: len(jobs), CutEvery: o.cutEvery,
	}
	out.WidthSource = "explicit"
	if in.WidthMM == 0 {
		out.WidthSource = "default"
		if in.MatchTape || in.AutoWidth {
			out.WidthSource = "detected"
		}
	}
	if isUSB(o.addr) {
		out.USBSerial = usbSerial(o.addr)
		out.Transport = "usb"
		out.Address = ""
	} else if isNetwork(o.addr) {
		out.Transport = "network"
		out.Address = o.addr[len(networkPrefix):]
		out.NetworkNote = "TCP submission only. Completion unknown."
		if o.needsMediaConfirmation() {
			out.NetworkNote += " No media or readiness check."
			if !o.allowUnverifiedMedia {
				out.OfflineOnly = true
				out.NetworkNote += " Verify the printer and standard tape, then plan with allowUnverifiedMedia=true."
			}
		}
		if !s.network.allows(o.model, o.addr) {
			out.OfflineOnly = true
			out.NetworkNote += " Configure --network-printer MODEL=IP for live access."
		}
	}
	if !o.halfCut && !o.special && profiles[o.model].MaxInterval > 0 {
		out.CutEvery = 1
	}
	label, copyIndex := 0, 0
	for j, job := range jobs {
		out.EncodedBytes += len(job.data)
		out.RawBytes += job.raw
		for i, dots := range job.lengthDots {
			length := job.pageMM(dots)
			out.Pages = append(out.Pages, plannedPage{len(out.Pages) + 1, label + 1, o.cutAfter(i+1, len(job.ends), j == len(jobs)-1), length})

			copyIndex++
			if n := in.Labels[label].Copies; n == nil || copyIndex == *n {
				label++
				copyIndex = 0
			}
		}
	}
	o.labels = nil
	if out.OfflineOnly {
		s.pending = nil
		return nil, out, nil
	}
	out.PlanID = rand.Text()
	s.pending = &printPlan{out.PlanID, time.Now(), o, jobs}
	return nil, out, nil
}
