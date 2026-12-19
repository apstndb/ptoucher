package main

import (
	"strings"
	"testing"
)

func standardFrame() []byte {
	b := make([]byte, 32)
	copy(b, "\x80\x20B0x0")
	b[10], b[11], b[24], b[25] = 36, 1, 1, 8
	return b
}

func TestTapeGuards(t *testing.T) {
	for _, flags := range []string{"--media none", "--media satin", "--background other", "--text-color 0x08", "--text-color black --text-color red", "--match-tape", "--offline --match-tape --media laminated", "--model E550W --network 192.0.2.1 --width 12 --allow-unverified-media --background white"} {
		if _, err := (selector{inventory: fixture()}).parsePrint(strings.Fields("print --dry-run "+flags+" A"), nil); err == nil {
			t.Fatal(flags)
		}
	}
	for _, tc := range []struct {
		flags string
		index int
		value byte
	}{
		{"--media laminated", 11, 3}, {"--background WHITE", 24, 3}, {"--text-color black", 25, 4}, {"--background white", 24, 2}, {"--text-color black", 25, 0},
	} {
		o, err := parsePrint(strings.Fields("print --usb "+tc.flags+" A"), nil)
		if err != nil {
			t.Fatal(err)
		}
		b := standardFrame()
		if err = o.selectMedia(b); err != nil {
			t.Fatal(err)
		}
		b[tc.index] = tc.value
		if err = o.selectMedia(b); err == nil {
			t.Fatal(tc)
		}
		jobs, err := prepareJobs(o)
		if err != nil {
			t.Fatal(err)
		}
		b[18] = 1
		calls := 0
		err = sendJobs(append(jobs, jobs...), func(printJob, bool) ([]byte, error) { calls++; return b, nil })
		if err == nil || calls != 1 {
			t.Fatal(tc, calls, err)
		}
	}
}

func TestTapeSelection(t *testing.T) {
	a, b := candidate{p910, "usb:A"}, candidate{p910, "usb:B"}
	calls := 0
	second := printerStatus{Idle: true, WidthMM: 36, Media: "laminated", Background: "clear", TextColor: "red"}
	s := selector{inventory: fixture(a, b), probe: func(c candidate) (printerStatus, error) {
		calls++
		if c == a {
			return printerStatus{Idle: true, WidthMM: 36, Media: "non-laminated", Background: "white", TextColor: "black"}, nil
		}
		return second, nil
	}}
	parse := func(flags string) (printOptions, error) {
		return s.parsePrint(strings.Fields("print --dry-run "+flags+" A"), nil)
	}
	if _, err := parse("--background clear"); err == nil || calls != 0 {
		t.Fatal(calls, err)
	}
	if _, err := parse("--match-tape --width 36"); err == nil {
		t.Fatal("width alone is ambiguous")
	}
	for _, flags := range []string{"--media laminated", "--background clear", "--text-color red", "--width 36 --background CLEAR --text-color red --media laminated"} {
		o, err := parse("--match-tape " + flags)
		if err != nil || o.addr != b.addr || o.width != 36 {
			t.Fatal(flags, o, err)
		}
	}
	for _, flags := range []string{"--text-color red --background white", "--media laminated --width 9"} {
		if _, err := parse("--match-tape " + flags); err == nil {
			t.Fatal(flags)
		}
	}
	second.Background = "other"
	if _, err := parse("--match-tape --background white"); err == nil {
		t.Fatal("unknown color ignored")
	}
}

func TestMCPTapeSwap(t *testing.T) {
	for _, idx := range []int{11, 24, 25} {
		b := standardFrame()
		s := printerMCP{inventory: fixture(candidate{p910, "usb:A"}), connect: func(_ model, _ string, use usePrinter) error {
			return use(b, "", func(printJob, bool) ([]byte, error) { t.Fatal("sent after swap"); return nil, nil })
		}}
		in := batchInput{MatchTape: true, tapeSpec: tapeSpec{"laminated", "white", "black"}, Labels: []labelInput{{Text: "A"}}}
		_, p, err := s.plan(t.Context(), in)
		if err != nil || p.PlanID == "" || p.WidthSource != "detected" || p.WidthMM != 36 || p.tapeSpec != in.tapeSpec {
			t.Fatal(p, err)
		}
		b[idx] = 3
		_, _, err = s.print(t.Context(), printRequest{p.PlanID, true})
		if err == nil {
			t.Fatal(idx)
		}
	}
}
