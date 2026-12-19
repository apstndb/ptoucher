package main

import (
	"bytes"
	"encoding/binary"
	"reflect"
	"strings"
	"testing"
)

func TestPrintInput(t *testing.T) {
	const addr = "00:11:22:33:44:55"
	for _, tc := range []struct {
		args  []string
		input string
		want  printOptions
	}{
		{[]string{"print", "--half-cut", "--no-final-cut", "A", "B"}, "", printOptions{settings: settings{compress: true}, addr: "", labels: []string{"A", "B"}, copies: 1, halfCut: true, noFinalCut: true}},
		{[]string{"print", "--usb", "--copies", "2"}, " A \r\n箱", printOptions{addr: "usb", labels: []string{" A ", "箱"}, copies: 2, halfCut: false, noFinalCut: false}},
		{[]string{"print", "--bluetooth", addr, "--half-cut", "A"}, "", printOptions{settings: settings{compress: true}, addr: addr, labels: []string{"A"}, copies: 1, halfCut: true, noFinalCut: false}},
		{[]string{"print", "--", "usb", "B"}, "", printOptions{settings: settings{compress: true}, addr: "", labels: []string{"usb", "B"}, copies: 1, halfCut: false, noFinalCut: false}},
		{[]string{"print", "usb", addr}, "", printOptions{settings: settings{compress: true}, labels: []string{"usb", addr}, copies: 1}},
		{[]string{"print", "--usb", "--", "-dry-run", "::"}, "", printOptions{addr: "usb", labels: []string{"-dry-run", "::"}, copies: 1}},
	} {
		got, err := parsePrint(tc.args, strings.NewReader(tc.input))
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%q: %+v %v", tc.args, got, err)
		}
	}
}

func TestPrintValidation(t *testing.T) {
	for _, s := range []string{"chain usb --dry-run 1", "print A -dry-run", "print A -copies 2", "print --usb --usb A", "print --bluetooth= A", "print", "print --copies 0 A", "print --copies 50 A B", "print --bluetooth bad A", "print --usb --bluetooth 00:11:22:33:44:55 A", "print A --half-cut", "print --unknown A"} {
		if _, err := parsePrint(strings.Fields(s), strings.NewReader("")); err == nil {
			t.Errorf("accepted %s", s)
		}
	}
	if _, err := parsePrint([]string{"print"}, strings.NewReader(strings.Repeat("a\n", 100))); err == nil {
		t.Fatal("accepted oversized stdin")
	}
	opts, err := parsePrint([]string{"print"}, strings.NewReader("A\nB\n  \n"))
	if err != nil {
		t.Fatal(err)
	}
	if job, err := buildJob(opts); err == nil || len(job.data) != 0 || !strings.Contains(err.Error(), "label 3") {
		t.Fatal("expected invalid final label and no job", err)
	}
}

func TestVariablePages(t *testing.T) {
	for _, cut := range []struct {
		half, noFinal            bool
		auto, interval, advanced byte
	}{
		{false, false, 64, 1, 8}, {true, false, 0, 0, 12}, {false, true, 64, 1, 0}, {true, true, 0, 0, 4},
	} {
		o := printOptions{labels: []string{"A", "箱B"}, copies: 2, halfCut: cut.half, noFinalCut: cut.noFinal}
		job, err := buildJob(o)
		if err != nil {
			t.Fatal(err)
		}
		if len(job.ends) != 4 || !bytes.Equal(job.data[:202], append(make([]byte, 200), 27, '@')) {
			t.Fatal("invalid initialization or page count")
		}
		start := uint32(202)
		for i, end := range job.ends {
			p := job.data[start:end]
			im, err := renderText(o.labels[i/2])
			if err != nil {
				t.Fatal(err)
			}
			if int(binary.LittleEndian.Uint32(p[15:])) != im.Rect.Dx() || !bytes.Equal(p[40:len(p)-1], rasterRows(im)) {
				t.Fatalf("wrong raster on page %d", i+1)
			}
			if p[19] != []byte{0, 1, 1, 2}[i] || p[len(p)-1] != []byte{12, 12, 12, 26}[i] || p[24] != cut.auto || p[28] != cut.interval || p[32] != cut.advanced {
				t.Fatalf("bad control codes: %x", p[:40])
			}
			start = end
		}
		if int(start) != len(job.data) {
			t.Fatal("trailing data")
		}
	}
}

func buildJob(o printOptions) (printJob, error) {
	jobs, err := prepareJobs(o)
	if err != nil {
		return printJob{}, err
	}
	return jobs[0], nil
}

func TestCutGroups(t *testing.T) {
	for _, tc := range []struct {
		args, input string
		pages       []int
		last        byte
	}{
		{"--cut-between-labels A A B :: B", "", []int{2, 1, 1}, 12},
		{"--no-final-cut A B :: C :: D E", "", []int{2, 1, 2}, 4},
		{"--no-final-cut", "A\r\n::\r\nB\nC", []int{1, 2}, 4},
		{"-- :: A::B", "", []int{2}, 12},
	} {
		t.Run(tc.args, func(t *testing.T) {
			opts, err := parsePrint(append([]string{"print", "--half-cut"}, strings.Fields(tc.args)...), strings.NewReader(tc.input))
			if err != nil {
				t.Fatal(err)
			}
			jobs, err := prepareJobs(opts)
			if err != nil || len(jobs) != len(tc.pages) {
				t.Fatal(len(jobs), err)
			}
			for i, j := range jobs {
				if len(j.ends) != tc.pages[i] {
					t.Fatalf("group %d: got %d pages", i, len(j.ends))
				}
				advanced := byte(12)
				if i == len(jobs)-1 {
					advanced = tc.last
				}
				start := uint32(202)
				for k, end := range j.ends {
					p := j.data[start:end]
					if p[24] != 0 || p[28] != 0 || p[32] != advanced || (p[len(p)-1] == 26) != (k == len(j.ends)-1) {
						t.Fatalf("unexpected group %d page %d", i, k)
					}
					start = end
				}
			}
		})
	}
}

func TestInvalidCutGroups(t *testing.T) {
	for _, args := range []string{":: A", "A ::", "A :: :: B", "--copies 50 A :: B"} {
		if _, err := parsePrint(strings.Fields("print "+args), strings.NewReader("")); err == nil {
			t.Errorf("accepted %s", args)
		}
	}
	o, err := parsePrint([]string{"print", "A", "::", "B", "::", " "}, strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	if jobs, err := prepareJobs(o); err == nil || len(jobs) != 0 {
		t.Fatal("invalid last group allowed partial job")
	}
}

func TestStopAfterUnconfirmedGroup(t *testing.T) {
	calls := 0
	err := sendJobs(make([]printJob, 3), func(job printJob, more bool) ([]byte, error) {
		calls++
		b := make([]byte, 32)
		copy(b, "\x80\x20B0x0")
		if calls == 1 {
			b[18] = 1
		}
		return b, nil
	})
	if err == nil || calls != 2 || !strings.Contains(err.Error(), "group 2/3") {
		t.Fatal(calls, err)
	}
}

func TestTransportCompression(t *testing.T) {
	const addr = "00:11:22:33:44:55"
	for _, tc := range []struct {
		args string
		mode byte
	}{
		{"print --dry-run A", 2},
		{"print --usb A", 0},
		{"print usb A", 2},
		{"print --bluetooth " + addr + " A", 2},
		{"print " + addr + " A", 2},
		{"print --compress --usb A", 2},
		{"print --compress=false --bluetooth " + addr + " A", 0},
		{"print --compress=false A", 0},
	} {
		t.Run(tc.args, func(t *testing.T) {
			o, err := parsePrint(strings.Fields(tc.args), strings.NewReader(""))
			if err != nil {
				t.Fatal(err)
			}
			j, err := buildJob(o)
			if err != nil {
				t.Fatal(err)
			}
			start := uint32(202)
			for _, end := range j.ends {
				if j.data[start+39] != tc.mode {
					t.Fatal("wrong compression mode", j.data[start+39])
				}
				start = end
			}
		})
	}
}

func TestRegularCutsMatchNativeJob(t *testing.T) {
	for _, tc := range []struct{ args, input, native string }{
		{"--copies 2 --cut-between-labels A B", "", "--copies 2 --cut-every 2 A B"},
		{"--copies 2 A :: B", "", "--copies 2 --cut-every 2 A B"},
		{"--usb --copies 33 A :: B :: C", "", "--usb --copies 33 --cut-every 33 A B C"},
		{"--cut-between-labels A A B B :: B B", "", "--cut-every 2 A A B B B B"},
		{"--no-final-cut", "A\nB\n::\nC\nD\n", "--no-final-cut --cut-every 2 A B C D"},
		{"A B :: C", "", "--cut-every 2 A B C"},
		{"--cut-between-labels A A B B C", "", "--cut-every 2 A A B B C"},
		{"--no-final-cut A B :: C", "", "--no-final-cut --cut-every 2 A B C"},
		{"--cut-every 2 A B C D :: E F", "", "--cut-every 2 A B C D E F"},
		{"--half-cut=false --copies 2 A :: B", "", "--half-cut=false --copies 2 --cut-every 1 A B"},
	} {
		t.Run(tc.args, func(t *testing.T) {
			build := func(args string) printJob {
				o, err := parsePrint(strings.Fields("print --half-cut "+args), strings.NewReader(tc.input))
				if err != nil {
					t.Fatal(err)
				}
				jobs, err := prepareJobs(o)
				if err != nil || len(jobs) != 1 {
					t.Fatalf("jobs=%d err=%v", len(jobs), err)
				}
				return jobs[0]
			}
			if !reflect.DeepEqual(build(tc.args), build(tc.native)) {
				t.Fatal("differs from explicit native interval")
			}
		})
	}
}

func TestKeepIrregularCuts(t *testing.T) {
	for _, args := range []string{"A B :: C :: D", "--no-final-cut A :: B C", "--cut-every 3 A B :: C D E", "--cut-between-labels A B B C"} {
		o, err := parsePrint(strings.Fields("print --half-cut "+args), strings.NewReader(""))
		if err != nil || len(o.cutBefore) == 0 {
			t.Fatal(args, o, err)
		}
	}
}
