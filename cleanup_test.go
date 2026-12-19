package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestExplicitDestinations(t *testing.T) {
	for _, args := range []string{"usb", "00:11:22:33:44:55", "--usb --bluetooth 00:11:22:33:44:55", "--usb extra", "--bluetooth="} {
		if _, _, err := parseStatus(strings.Fields(args)); err == nil {
			t.Fatal(args)
		}
	}
	for args, want := range map[string]string{"--usb": "usb:001Ab", "--bluetooth 00-11-22-33-44-55": "00:11:22:33:44:55", "--model P900W --network 192.0.2.1": "tcp://192.0.2.1"} {
		_, got, err := parseStatus(strings.Fields(args))
		if err != nil || got != want {
			t.Fatal(args, got, err)
		}
	}
}

func TestLengthBoundaries(t *testing.T) {
	for _, m := range []model{p910, p710} {
		build := func(length string) printJob {
			args := []string{"print", "--dry-run", "--model", m.String()}
			if length != "" {
				args = append(args, "--length", length)
			}
			o, err := parsePrint(append(args, "A"), nil)
			if err != nil {
				t.Fatal(err)
			}
			jobs, err := prepareJobs(o)
			if err != nil {
				t.Fatal(err)
			}
			return jobs[0]
		}
		if !bytes.Equal(build("").data, build("0mm").data) {
			t.Fatal(m, "zero must select automatic length")
		}
		want := 14173
		if m == p710 {
			want = 7087
		}
		if got := build("1000").lengthDots[0]; got != want {
			t.Fatal(m, got)
		}
		for _, length := range []string{"0.0001", "1000.01", "-1"} {
			if _, err := parsePrint([]string{"print", "--model", m.String(), "--length", length, "X"}, nil); err == nil {
				t.Fatal(m, length)
			}
		}
	}
}

func TestMCPPartialInterval(t *testing.T) {
	s := printerMCP{}
	two := 2
	in := batchInput{Labels: []labelInput{{Text: "A", Copies: &two}, {Text: "B"}}, Cut: cutInput{BetweenCopies: "half"}}
	_, p, err := s.plan(t.Context(), in)
	if err != nil || p.WidthSource != "default" || p.WidthMM != 9 || p.Jobs != 1 || p.CutEvery != 2 || p.EstimatedLeadMM != 25 || len(p.Pages) != 3 || p.Pages[0].Cut != "half" || p.Pages[1].Cut != "full" || p.Pages[2].Cut != "full" {
		t.Fatal(p, err)
	}
	in.WidthMM = 36
	_, p, err = s.plan(t.Context(), in)
	if err != nil || p.WidthSource != "explicit" || p.WidthMM != 36 {
		t.Fatal(p, err)
	}
}

func TestManualMediaConfirmation(t *testing.T) {
	s := printerMCP{network: make(networkPrinters)}
	if err := s.network.add("E550W=192.0.2.1"); err != nil {
		t.Fatal(err)
	}
	in := batchInput{destination: destination{Transport: "network", Model: "E550W", Address: "192.0.2.1"}, WidthMM: 12, Labels: []labelInput{{Text: "A"}}}
	_, p, err := s.plan(t.Context(), in)
	if err != nil || !p.OfflineOnly || p.PlanID != "" || !strings.Contains(p.NetworkNote, "allowUnverifiedMedia") {
		t.Fatal(p, err)
	}
	in.AllowUnverifiedMedia = true
	_, p, err = s.plan(t.Context(), in)
	if err != nil || p.OfflineOnly || p.PlanID == "" || !s.pending.opts.allowUnverifiedMedia {
		t.Fatal(p, err)
	}
	in.Model = "P900W"
	if _, err := in.options(); err == nil {
		t.Fatal("allowed status bypass on P900W")
	}
	args := []string{"print", "--model", "E550W", "--network", "192.0.2.1", "--width", "12"}
	o, err := parsePrint(append(args, "A"), nil)
	if err != nil {
		t.Fatal(err)
	}
	ep := networkEndpoint{ip: "127.0.0.1"}
	if _, err := ep.submit(t.Context(), o, nil); err == nil || !strings.Contains(err.Error(), "--allow-unverified-media") {
		t.Fatal(err)
	}
	o, err = parsePrint(append(args, "--allow-unverified-media", "A"), nil)
	if err != nil || !o.allowUnverifiedMedia {
		t.Fatal(o, err)
	}
}
