package main

import (
	"bytes"
	"context"
	"fmt"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// IOBluetooth requires the main thread. Keep SDK I/O on its own goroutine
// and serialize tool calls on the locked thread, including plan consumption.
type printerMCP struct {
	cache     identityCache
	queue     chan func()
	done      chan struct{}
	connect   func(model, string, usePrinter) error
	pending   *printPlan
	network   networkPrinters
	inventory inventoryFunc
}

func (s *printerMCP) run(ctx context.Context, readOnly bool, transport mcp.Transport) error {
	return s.dispatch(func() error { return s.server(readOnly).Run(ctx, transport) })
}

func (s *printerMCP) dispatch(serve func() error) error {
	s.queue = make(chan func())
	s.done = make(chan struct{})
	finished := make(chan error, 1)
	go func() { finished <- serve() }()
	defer close(s.done)
	for {
		select {
		case err := <-finished:
			return err
		case run := <-s.queue:
			run()
		}
	}
}

func tool[In, Out any](server *mcp.Server, s *printerMCP, name, description string, fn func(context.Context, In) (*mcp.CallToolResult, Out, error)) {
	t := &mcp.Tool{Name: name, Description: description, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: name != "print_labels"}}
	mcp.AddTool(server, t, func(ctx context.Context, _ *mcp.CallToolRequest, in In) (res *mcp.CallToolResult, out Out, err error) {
		completed := make(chan struct{})
		select {
		case <-ctx.Done():
			return nil, out, ctx.Err()
		case <-s.done:
			return nil, out, fmt.Errorf("server stopped")
		case s.queue <- func() {
			defer close(completed)
			if err = ctx.Err(); err == nil {
				res, out, err = fn(ctx, in)
			}
		}:
			// A running hardware operation must settle even if the client cancels.
			<-completed
			return
		}
	})
}

func (s *printerMCP) server(readOnly bool) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "ptoucher", Version: appVersion()}, nil)
	tool(server, s, "list_tape_conditions", "List accepted widths, media, backgrounds and text colors offline. Optionally restrict by model. Values are independent, not a catalog of available combinations.", listTapeConditions)
	tool(server, s, "list_printers", "Check build.usb for compiled USB support. List printer profiles with USB, Bluetooth and network support, paired Bluetooth addresses and USB counts. Each profile has devices.usbCount, devices.usbSerials and devices.bluetoothAddresses. Use usbSerial to select a USB device. Network status and printing require a configured --network-printer MODEL=IP.", listPrinters)
	tool(server, s, "get_status", "Query an idle printer for tape, battery and errors. Network requires --network-printer and excludes PT-E550W. Do not query during a print.", s.status)
	tool(server, s, "preview_label", "Render one label as a PNG. Cross-link identification with select=unique, autoWidth and matchTape can query status. Pass labels with exactly one item and one copy. Feed margins are outside the image.", s.previewLabel)
	tool(server, s, "plan_print", "Select a printer automatically. Cross-link identification with select=unique, autoWidth and matchTape can query status. Prepare a batch and report page cuts, job count, bytes and estimated tape use and efficiency assuming 25 mm of lead per job. Only the latest plan is valid, for 10 minutes. Offline-only links and unconfigured network targets return an empty plan ID. No physical printing.", s.plan)
	if !readOnly {
		tool(server, s, "print_labels", "Physically print the latest plan once. Requires explicit user authorization and confirm=true. Verify the plan and destination first. Network reports submission only, with manual media confirmation required on PT-E550W. Never replay uncertain prints.", s.print)
	}
	return server
}

type printerDevices struct {
	USBSerials         []string `json:"usbSerials" jsonschema:"Readable USB serials for this model. Duplicate values cannot select a unique printer."`
	USBCount           *int     `json:"usbCount,omitempty" jsonschema:"Omitted when USB enumeration is unavailable. Includes devices without readable serials."`
	BluetoothAddresses []string `json:"bluetoothAddresses" jsonschema:"Paired Classic addresses. Specify one when multiple printers match."`
}

type listedProfile struct {
	profile
	Devices printerDevices `json:"devices"`
}

type printerList struct {
	Build    buildInfo       `json:"build" jsonschema:"Compiled features of this server, independent of model support and attached devices."`
	Profiles []listedProfile `json:"profiles"`
	USBError string          `json:"usbError,omitempty"`
}

func listPrinters(context.Context, struct{}) (*mcp.CallToolResult, printerList, error) {
	inventory, err := usbInventory()
	out := printerList{Build: currentBuild()}
	if err != nil {
		out.USBError = err.Error()
	}
	for i, p := range profiles {
		d := printerDevices{USBSerials: []string{}, BluetoothAddresses: []string{}}
		if p.Transports.Bluetooth.live() {
			d.BluetoothAddresses = model(i).pairedAddresses()
		}
		if err == nil {
			serials := inventory[model(i)]
			n := len(serials)
			for _, serial := range serials {
				if serial != "" {
					d.USBSerials = append(d.USBSerials, serial)
				}
			}
			d.USBCount = &n
		}
		out.Profiles = append(out.Profiles, listedProfile{p, d})
	}
	return nil, out, nil
}

func (s *printerMCP) withDevice(m model, addr string, use usePrinter) error {
	if err := m.checkLive(addr); err != nil {
		return err
	}
	if addr == "" {
		return fmt.Errorf("unresolved printer")
	}
	return s.connect(m, addr, use)
}

type printerStatus struct {
	Serial       string  `json:"serial,omitempty"`
	Transport    string  `json:"transport"`
	Address      string  `json:"address,omitempty"`
	USBSerial    *string `json:"usbSerial,omitempty"`
	Model        string  `json:"model"`
	Experimental bool    `json:"experimental"`
	Summary      string  `json:"summary"`
	WidthMM      float64 `json:"widthMm"`
	Media        string  `json:"media"`
	Background   string  `json:"background"`
	TextColor    string  `json:"textColor"`
	Idle         bool    `json:"idle"`
}

func (s *printerMCP) selector(ctx context.Context) selector {
	return selector{inventory: s.inventory, network: s.network, cache: s.cache, probe: func(c candidate) (printerStatus, error) { return s.readStatus(ctx, c) }}
}

func (s *printerMCP) status(ctx context.Context, d destination) (*mcp.CallToolResult, printerStatus, error) {
	var out printerStatus
	if s.inventory != nil {
		sel := s.selector(ctx)
		target, _, err := sel.selectPrinter(d, false)
		if err != nil {
			return nil, out, err
		}
		d = target
	}
	m, addr, err := d.resolve()
	if err != nil {
		return nil, out, err
	}
	if isNetwork(addr) && !s.network.allows(m, addr) {
		return nil, out, fmt.Errorf("configure --network-printer MODEL=IP on the server")
	}
	out, err = s.readStatus(ctx, candidate{m: m, addr: addr})
	return nil, out, err
}

func (s *printerMCP) readStatus(ctx context.Context, c candidate) (printerStatus, error) {
	var out printerStatus
	if err := ctx.Err(); err != nil {
		return out, err
	}
	m, addr := c.m, c.addr
	connect := s.withDevice
	if isNetwork(addr) {
		connect = func(m model, addr string, use usePrinter) error { return networkStatus(ctx, m, addr, use) }
	}
	err := connect(m, addr, func(b []byte, serial string, _ sendGroup) error {
		line, err := m.decodeStatus(b)
		if err != nil {
			return err
		}
		target := candidate{m: m, addr: addr}.destination()
		out = printerStatus{Serial: serial, Transport: target.Transport, Address: target.Address, USBSerial: target.USBSerial,
			Model: m.String(), Experimental: profiles[m].Transports.forAddress(addr) == experimental, Summary: line,
			WidthMM: millimeters(b[10]), Media: label(b[11], mediaNames), Background: label(b[24], tapeColors), TextColor: label(b[25], textColors),
			Idle: idleStatus(b),
		}
		return nil
	})
	return out, err
}

func (s *printerMCP) previewLabel(ctx context.Context, in batchInput) (*mcp.CallToolResult, any, error) {
	o, err := s.options(ctx, in)
	if err != nil {
		return nil, nil, err
	}
	var buf bytes.Buffer
	if err := writePreview(&buf, o); err != nil {
		return nil, nil, err
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.ImageContent{Data: buf.Bytes(), MIMEType: "image/png"}}}, nil, nil
}

type printRequest struct {
	PlanID  string `json:"planId" jsonschema:"Exact planId returned by plan_print in this MCP session"`
	Confirm bool   `json:"confirm" jsonschema:"Set true only when the user requested this physical print"`
}

type printResult struct {
	Submitted         int    `json:"submitted,omitempty"`
	CompletionUnknown bool   `json:"completionUnknown,omitempty"`
	PlanID            string `json:"planId"`
	Completed         int    `json:"completed"`
	TransferUS        int64  `json:"transferUs"`
	CompletionWaitUS  int64  `json:"completionWaitUs"`
	ReadyWaitUS       int64  `json:"readyWaitUs"`
	SendWaitUS        int64  `json:"sendWaitUs"`
}

func (s *printerMCP) print(ctx context.Context, in printRequest) (*mcp.CallToolResult, printResult, error) {
	var out printResult
	if !in.Confirm {
		return nil, out, fmt.Errorf("physical printing requires confirmation")
	}
	p := s.pending
	if p == nil || p.id != in.PlanID || time.Since(p.created) > 10*time.Minute {
		return nil, out, fmt.Errorf("unknown, expired or consumed plan. Check prior output before planning another print")
	}
	// Consume before opening the device. A failure after a partial write must
	// never make the same request eligible for another send.
	s.pending = nil
	if isNetwork(p.opts.addr) {
		if !s.network.allows(p.opts.model, p.opts.addr) {
			return nil, out, fmt.Errorf("network printer not configured")
		}
		result, err := submitNetwork(ctx, p.opts, p.jobs)
		result.PlanID = p.id
		return nil, result, err
	}
	out.PlanID = p.id
	err := s.withDevice(p.opts.model, p.opts.addr, func(b []byte, _ string, send sendGroup) error {
		if err := p.opts.selectMedia(b); err != nil {
			return err
		}
		for i := range p.jobs {
			p.jobs[i].media = p.opts.media
		}
		start := time.Now()
		err := sendJobs(p.jobs, func(job printJob, more bool) ([]byte, error) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			return send(job, more)
		})
		out.SendWaitUS = time.Since(start).Microseconds()
		var total pageTiming
		for _, j := range p.jobs {
			for _, t := range j.timings {
				if !t.confirmed {
					continue
				}
				out.Completed++
				total.transfer += t.transfer
				total.completionWait += t.completionWait
				total.readyWait += t.readyWait
			}
		}
		out.TransferUS = total.transfer.Microseconds()
		out.CompletionWaitUS = total.completionWait.Microseconds()
		out.ReadyWaitUS = total.readyWait.Microseconds()
		return err
	})
	if err != nil {
		return nil, out, fmt.Errorf("%d confirmed pages, check printer before retrying: %w", out.Completed, err)
	}
	return nil, out, nil
}
