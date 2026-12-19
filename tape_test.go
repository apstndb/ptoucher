package main

import (
	"math"
	"strings"
	"testing"
)

func TestTapeEstimate(t *testing.T) {
	for _, tc := range []struct {
		args        string
		pages, jobs int
	}{
		{"A", 1, 1},
		{"--copies 10 A", 10, 1},
		{"--half-cut --copies 2 A :: B", 4, 1},
		{"--half-cut A :: B C :: D", 4, 3},
		{"--half-cut A B :: C", 3, 1},
		{"--no-final-cut A", 1, 1},
		{"--model P710BT --copies 2 A", 2, 1},
	} {
		t.Run(tc.args, func(t *testing.T) {
			o, err := parsePrint(strings.Fields("print --dry-run --length 25.4 --margin 2 "+tc.args), nil)
			if err != nil {
				t.Fatal(err)
			}
			jobs, err := prepareJobs(o)
			if err != nil {
				t.Fatal(err)
			}
			got := estimateTape(jobs)
			nominal, lead := 25.4*float64(tc.pages), 25*float64(tc.jobs)
			if math.Abs(got.NominalMM-nominal) > 1e-8 || got.EstimatedLeadMM != lead ||
				math.Abs(got.EstimatedTapeMM-(nominal+lead)) > 1e-8 || math.Abs(got.EfficiencyPercent-100*nominal/(nominal+lead)) > 1e-8 {
				t.Fatal(got)
			}
		})
	}
}
