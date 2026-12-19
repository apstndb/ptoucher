package main

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"os"
	"strings"
	"time"

	"github.com/gosnmp/gosnmp"
)

const mediaNotice = "PT-E550W network printing requires --allow-unverified-media after checking the printer, readiness and tape manually"

func (o printOptions) needsMediaConfirmation() bool { return o.model == e550 && isNetwork(o.addr) }

const networkPrefix = "tcp://"

func isNetwork(addr string) bool { return strings.HasPrefix(addr, networkPrefix) }

func networkAddress(m model, ip string) (string, error) {
	a, err := netip.ParseAddr(ip)
	if err != nil || a.Zone() != "" || !a.Unmap().IsGlobalUnicast() {
		return "", fmt.Errorf("network requires a unicast printer IP without a port")
	}
	addr := networkPrefix + a.Unmap().String()
	return addr, m.checkLive(addr)
}

// A client can plan offline, but only the operator may choose live LAN targets.
type networkPrinters map[string]model

func (n networkPrinters) add(value string) error {
	name, ip, _ := strings.Cut(value, "=")
	m, err := parseModel(name)
	if err != nil {
		return err
	}
	addr, err := networkAddress(m, ip)
	if err != nil {
		return err
	}
	if old, ok := n[addr]; ok && old != m {
		return fmt.Errorf("conflicting models for %s", ip)
	}
	n[addr] = m
	return nil
}

func (n networkPrinters) allows(m model, addr string) bool {
	selected, ok := n[addr]
	return ok && selected == m
}

// Brother's command FAQ lists this status OID for three PT models.
// See DESIGN.md for the PT-E550W exception and the one-way raster flow.
const statusOID = ".1.3.6.1.4.1.2435.3.3.9.1.6.1.0"

type networkEndpoint struct {
	ip        string
	snmpPort  uint16
	printPort string
}

func printerEndpoint(addr string) networkEndpoint {
	return networkEndpoint{strings.TrimPrefix(addr, networkPrefix), 161, "9100"}
}

func (e networkEndpoint) readStatus(ctx context.Context, m model) ([]byte, error) {
	if m != p900w && m != p950 && m != p750 {
		return nil, fmt.Errorf("%s network status unavailable", m)
	}
	packet, err := e.statusPacket(ctx)
	if err != nil {
		return nil, err
	}
	return statusFrame(m, packet)
}

func (e networkEndpoint) statusPacket(ctx context.Context) (*gosnmp.SnmpPacket, error) {
	community := os.Getenv("PTOUCHER_SNMP_COMMUNITY")
	if community == "" {
		community = "public"
	}
	client := gosnmp.GoSNMP{Target: e.ip, Port: e.snmpPort, Community: community, Version: gosnmp.Version1, Timeout: 3 * time.Second, Context: ctx}
	if err := client.Connect(); err != nil {
		return nil, err
	}
	defer client.Conn.Close()
	packet, err := client.Get([]string{statusOID})
	if err != nil {
		return nil, fmt.Errorf("SNMP status: %w", err)
	}
	return packet, nil
}

// Identify only an explicit CLI IP. The send path checks the model again
// under its own lock immediately before submission.
func detectNetworkModel(ip string) (model, error) {
	var found model
	models := []model{p900w, p950, p750}
	err := withNetworkLock(networkPrefix+ip, models, func() error {
		packet, err := printerEndpoint(ip).statusPacket(context.Background())
		if err != nil {
			return fmt.Errorf("cannot infer network model, specify --model: %w", err)
		}
		for _, m := range models {
			if _, err := statusFrame(m, packet); err == nil {
				found = m
				return nil
			}
		}
		return fmt.Errorf("unrecognized network model, specify --model")
	})
	return found, err
}

func statusFrame(m model, p *gosnmp.SnmpPacket) ([]byte, error) {
	if p.Error == gosnmp.NoError && len(p.Variables) == 1 {
		v := p.Variables[0]
		b, _ := v.Value.([]byte)
		if v.Name == statusOID && v.Type == gosnmp.OctetString && m.matches(b) {
			return b, nil
		}
	}
	return nil, fmt.Errorf("expected a 32-byte %s SNMP status response", m)
}

func networkStatus(ctx context.Context, m model, addr string, use usePrinter) error {
	return withNetworkLock(addr, []model{m}, func() error {
		frame, err := printerEndpoint(addr).readStatus(ctx, m)
		if err != nil {
			return err
		}
		return use(frame, "", nil)
	})
}

func submitNetwork(ctx context.Context, o printOptions, jobs []printJob) (printResult, error) {
	var out printResult
	err := withNetworkLock(o.addr, []model{o.model}, func() error {
		e := printerEndpoint(o.addr)
		if _, err := networkAddress(o.model, e.ip); err != nil {
			return err
		}
		var err error
		out, err = e.submit(ctx, o, jobs)
		return err
	})
	return out, err
}

func (e networkEndpoint) submit(ctx context.Context, o printOptions, jobs []printJob) (printResult, error) {
	var out printResult
	if o.width == 0 {
		return out, fmt.Errorf("network requires an explicit tape width")
	}
	if !o.needsMediaConfirmation() {
		frame, err := e.readStatus(ctx, o.model)
		if err != nil {
			return out, err
		}
		if err := o.selectMedia(frame); err != nil {
			return out, err
		}
	} else {
		if !o.allowUnverifiedMedia {
			return out, fmt.Errorf("%s", mediaNotice)
		}
		fmt.Fprintln(os.Stderr, "PT-E550W network printing has no media or readiness check")
	}
	dialer := net.Dialer{Timeout: 5 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(e.ip, e.printPort))
	if err != nil {
		return out, err
	}
	start := time.Now()
	err = writeRaster(ctx, conn, jobs)
	if err != nil {
		return out, fmt.Errorf("network print outcome unknown, check printer before retrying: %w", err)
	}
	out.TransferUS = time.Since(start).Microseconds()
	out.SendWaitUS = out.TransferUS
	out.CompletionUnknown = true
	for _, j := range jobs {
		out.Submitted += len(j.ends)
	}
	return out, nil
}

func writeRaster(ctx context.Context, c net.Conn, jobs []printJob) (err error) {
	defer func() {
		if closeErr := c.Close(); err == nil {
			err = closeErr
		}
	}()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	for _, j := range jobs {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := c.SetWriteDeadline(time.Now().Add(2 * time.Minute)); err != nil {
			return err
		}
		if _, err := c.Write(j.data); err != nil {
			return err
		}
	}
	return nil
}
