package main

// TapeEstimate assumes a fresh start for each encoded job. The printer's
// current position after a previous chain print is unknown to offline plans.
type TapeEstimate struct {
	NominalMM         float64 `json:"nominalMm" jsonschema:"Total label length including margins in mm"`
	EstimatedLeadMM   float64 `json:"estimatedLeadMm" jsonschema:"Estimated extra feed at 25 mm per job"`
	EstimatedTapeMM   float64 `json:"estimatedTapeMm" jsonschema:"Total estimated consumption including lead in mm"`
	EfficiencyPercent float64 `json:"efficiencyPercent" jsonschema:"Nominal length as a percentage of estimated consumption"`
}

func (j printJob) pageMM(dots int) float64 {
	return float64(dots) * 25.4 / float64(profiles[j.model].DPI)
}

func estimateTape(jobs []printJob) TapeEstimate {
	// See DESIGN.md for the PT-P910BT FAQ and assumptions for other models.
	const leadPerJobMM = 25
	t := TapeEstimate{EstimatedLeadMM: leadPerJobMM * float64(len(jobs))}
	for _, job := range jobs {
		for _, dots := range job.lengthDots {
			t.NominalMM += job.pageMM(dots)
		}
	}
	t.EstimatedTapeMM = t.NominalMM + t.EstimatedLeadMM
	if t.EstimatedTapeMM > 0 {
		t.EfficiencyPercent = 100 * t.NominalMM / t.EstimatedTapeMM
	}
	return t
}
