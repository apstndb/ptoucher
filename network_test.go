package main

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/gosnmp/gosnmp"
)

func TestNetworkTargets(t *testing.T) {
	for _, args := range []string{
		"--network 192.0.2.1 --width 12",
		"--model P900W --network 192.0.2.1",
		"--model P900W --network 192.0.2.1:9100 --width 12",
		"--model P900W --network 192.0.2.1 --width 12 --usb",
		"--model P900W --network 192.0.2.1 --width 12 --bluetooth 00:11:22:33:44:55",
		"--model P750W --network 192.0.2.1 --width 36",
	} {
		if _, err := parsePrint(strings.Fields("print "+args+" X"), nil); err == nil {
			t.Fatal(args)
		}
	}
	s := printerMCP{network: make(networkPrinters)}
	in := batchInput{destination: destination{Model: "P900W", Transport: "network", Address: "192.0.2.1"}, Labels: []labelInput{{Text: "A"}}}
	if _, _, err := s.plan(t.Context(), in); err == nil {
		t.Fatal("missing width")
	}
	in.WidthMM = 12
	_, p, err := s.plan(t.Context(), in)
	if err != nil || !p.OfflineOnly || p.PlanID != "" {
		t.Fatal(p, err)
	}
	if _, _, err = s.status(t.Context(), in.destination); err == nil {
		t.Fatal("unconfigured network access")
	}
	if err = s.network.add("P900W=192.0.2.1"); err != nil {
		t.Fatal(err)
	}
	if err = s.network.add("E550W=192.0.2.1"); err == nil {
		t.Fatal("conflicting printer")
	}
	_, p, err = s.plan(t.Context(), in)
	if err != nil || p.OfflineOnly || p.PlanID == "" || p.Address != in.Address || p.Transport != "network" || p.Compressed || p.NetworkNote == "" {
		t.Fatal(p, err)
	}
}

// Only ephemeral loopback ports. Exercise SNMP and a single TCP stream
// across nonuniform cut groups without contacting a printer.
func TestNetworkSubmission(t *testing.T) {
	for _, m := range []model{p900w, p950, p750, e550} {
		t.Run(m.String(), func(t *testing.T) {
			o, err := parsePrint([]string{"print", "--model", m.String(), "--network", "192.0.2.1", "--width", "12", "--half-cut", "A", "::", "B", "C", "::", "D"}, nil)
			if err != nil || o.compress {
				t.Fatal(err)
			}
			if m == e550 {
				o.allowUnverifiedMedia = true
			}
			jobs, err := prepareJobs(o)
			if err != nil || len(jobs) != 3 {
				t.Fatal(len(jobs), err)
			}
			var want bytes.Buffer
			for _, job := range jobs {
				want.Write(job.data)
			}
			if bytes.Count(want.Bytes(), []byte("\x1bi!\x01")) != 4 {
				t.Fatal("automatic notifications")
			}
			ln, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer ln.Close()
			ep := networkEndpoint{ip: "127.0.0.1", printPort: fmt.Sprint(ln.Addr().(*net.TCPAddr).Port)}
			if m != e550 {
				udp, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
				if err != nil {
					t.Fatal(err)
				}
				defer udp.Close()
				ep.snmpPort = uint16(udp.LocalAddr().(*net.UDPAddr).Port)
				go func() {
					for _, w := range []byte{9, 12, 12} {
						buf := make([]byte, 2048)
						n, peer, err := udp.ReadFromUDP(buf)
						if err != nil {
							return
						}
						var codec gosnmp.GoSNMP
						pkt, err := codec.SnmpDecodePacket(buf[:n])
						if err != nil || pkt.PDUType != gosnmp.GetRequest || len(pkt.Variables) != 1 || pkt.Variables[0].Name != statusOID {
							return
						}
						frame := make([]byte, 32)
						copy(frame, "\x80\x20B0x0")
						frame[4], frame[10], frame[11] = profiles[m].code, w, 1
						frame[24], frame[25] = 1, 8
						pkt.PDUType = gosnmp.GetResponse
						pkt.Variables[0].Type = gosnmp.OctetString
						pkt.Variables[0].Value = frame
						data, err := pkt.MarshalMsg()
						if err != nil {
							return
						}
						if _, err = udp.WriteToUDP(data, peer); err != nil {
							return
						}
					}
				}()
				if _, err = ep.submit(t.Context(), o, jobs); err == nil || !strings.Contains(err.Error(), "width") {
					t.Fatal(err)
				}
				o.tape = tapeSpec{"laminated", "white", "red"}
				if _, err = ep.submit(t.Context(), o, jobs); err == nil || !strings.Contains(err.Error(), "tape mismatch") {
					t.Fatal(err)
				}
				o.tape.TextColor = "black"
			}
			got := make(chan []byte, 1)
			go func() {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				defer c.Close()
				data, _ := io.ReadAll(c)
				got <- data
			}()
			result, err := ep.submit(t.Context(), o, jobs)
			if err != nil || result.Completed != 0 || !result.CompletionUnknown || result.Submitted != 4 {
				t.Fatal(result, err)
			}
			select {
			case data := <-got:
				if !bytes.Equal(data, want.Bytes()) {
					t.Fatal("unexpected raster stream")
				}
			case <-time.After(2 * time.Second):
				t.Fatal("no EOF")
			}
		})
	}
}
