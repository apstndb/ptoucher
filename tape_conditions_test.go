package main

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestTapeConditions(t *testing.T) {
	for _, name := range []string{"", "PT-P910BT", "p710bt"} {
		var buf bytes.Buffer
		args := []string{"--json"}
		if name != "" {
			args = append(args, "--model", name)
		}
		if err := writeTapes(&buf, args); err != nil {
			t.Fatal(err)
		}
		var cli tapeConditions
		if err := json.Unmarshal(buf.Bytes(), &cli); err != nil {
			t.Fatal(err)
		}
		_, got, err := listTapeConditions(t.Context(), tapeQuery{Model: name})
		if err != nil || !reflect.DeepEqual(cli, got) {
			t.Fatal(got, cli, err)
		}
		if !slices.IsSorted(got.Widths) || got.Widths[0] != 3.5 || !slices.Contains(got.TextColors, "black") || !slices.Contains(got.Backgrounds, "clear") {
			t.Fatal(got)
		}
		if name == "p710bt" {
			if !slices.Equal(got.Media, []string{"laminated", "non-laminated"}) || slices.Max(got.Widths) != 24 || len(got.Special) != 0 {
				t.Fatal(got)
			}
		} else if !slices.Equal(got.Special, []string{"fabric", "satin"}) || slices.Max(got.Widths) != 36 {
			t.Fatal(got)
		}
		for i, group := range [][]string{got.Media, got.Backgrounds, got.TextColors} {
			if !slices.IsSorted(group) {
				t.Fatal(group)
			}
			for _, v := range group {
				var spec tapeSpec
				fields := []*tapeName{&spec.Media, &spec.Background, &spec.TextColor}
				*fields[i] = tapeName(v)
				if err := spec.normalize(); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

func TestMCPAutoWidth(t *testing.T) {
	a, b := candidate{p910, "usb:A"}, candidate{p910, "usb:B"}
	calls := 0
	frame := standardFrame()
	s := printerMCP{inventory: fixture(a, b), connect: func(_ model, addr string, use usePrinter) error {
		calls++
		if addr != a.addr {
			t.Fatal(addr)
		}
		return use(frame, "", func(printJob, bool) ([]byte, error) { t.Fatal("sent after width change"); return nil, nil })
	}}
	for _, bad := range []batchInput{
		{AutoWidth: true}, {AutoWidth: true, WidthMM: 12}, {AutoWidth: true, Offline: true},
		{AutoWidth: true, destination: destination{Model: "P950NW", Address: "192.0.2.1"}},
	} {
		if _, err := s.options(t.Context(), bad); err == nil || calls != 0 {
			t.Fatal(bad, err, calls)
		}
	}
	s.inventory = fixture()
	in := batchInput{AutoWidth: true, Labels: []labelInput{{Text: "A"}}}
	if _, err := s.options(t.Context(), in); err == nil {
		t.Fatal("offline fallback")
	}
	s.inventory = fixture(a)
	for _, bad := range []batchInput{{AutoWidth: true, WidthMM: 12}, {AutoWidth: true, Offline: true}} {
		if _, err := s.options(t.Context(), bad); err == nil || calls != 0 {
			t.Fatal(bad, err, calls)
		}
	}
	_, plan, err := s.plan(t.Context(), in)
	if err != nil || plan.PlanID == "" || plan.WidthSource != "detected" || plan.WidthMM != 36 || plan.USBSerial != "A" || calls != 1 {
		t.Fatal(plan, err, calls)
	}
	frame[10] = 12
	_, _, err = s.print(t.Context(), printRequest{plan.PlanID, true})
	if err == nil || !strings.Contains(err.Error(), "width") || calls != 2 {
		t.Fatal(err, calls)
	}
	frame[10] = 4
	in.MatchTape = true
	in.Background = "white"
	o, err := s.options(t.Context(), in)
	if err != nil || o.width != 4 || calls != 3 {
		t.Fatal(o, err, calls)
	}
	frame[10] = 0
	in.MatchTape = false
	if _, err := s.options(t.Context(), in); err == nil {
		t.Fatal("unknown width")
	}
	frame[10], frame[19] = 12, 1
	if _, err := s.options(t.Context(), in); err == nil {
		t.Fatal("busy printer")
	}
}
