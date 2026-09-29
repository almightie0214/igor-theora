package studio

import (
	"math"
	"slices"
)

type workflowMeterTotals struct {
	Known, Unknown uint64
	Inclusions     [5]uint64
}
type workflowUsageTotals [5]workflowMeterTotals

var meterInclusions = []string{"total", "included_in_input", "included_in_output", "exclusive", "mixed"}

func workflowDimensionUnknown(total workflowMeterTotals) bool {
	if total.Unknown != 0 {
		return true
	}
	// A current aggregate reports total input/output. Incompatible or subset
	// observations remain visible in the breakdown, not a confirmed total.
	for _, count := range total.Inclusions[1:] {
		if count != 0 {
			return true
		}
	}
	return false
}

func executionUsageDimensions(u *ExecutionUsageObservation) []*ExecutionMeterObservation {
	return []*ExecutionMeterObservation{&u.Input, &u.Output, &u.CacheRead, &u.CacheWrite, &u.Reasoning}
}

func workflowUsageContribution(usage *ExecutionUsageObservation) (out workflowUsageTotals) {
	if usage == nil {
		return out
	}
	for i, dimension := range executionUsageDimensions(usage) {
		out[i].Known, out[i].Unknown = dimension.Known, uint64(dimension.Unknown)
		if index := slices.Index(meterInclusions, dimension.Inclusion); index >= 0 {
			out[i].Inclusions[index] = 1
		}
	}
	return out
}

func replaceWorkflowUsage(total *workflowUsageTotals, old, next workflowUsageTotals) error {
	for i := range total {
		if err := replaceWorkflowCounter(&total[i].Known, old[i].Known, next[i].Known); err != nil {
			return err
		}
		if err := replaceWorkflowCounter(&total[i].Unknown, old[i].Unknown, next[i].Unknown); err != nil {
			return err
		}
		for j := range total[i].Inclusions {
			if err := replaceWorkflowCounter(&total[i].Inclusions[j], old[i].Inclusions[j], next[i].Inclusions[j]); err != nil {
				return err
			}
		}
	}
	return nil
}

func replaceWorkflowCounter(total *uint64, old, next uint64) error {
	if *total < old || math.MaxUint64-(*total-old) < next {
		return ErrConflict
	}
	*total = *total - old + next
	return nil
}

func publicWorkflowUsage(totals workflowUsageTotals) *ExecutionUsageObservation {
	if totals == (workflowUsageTotals{}) {
		return nil
	}
	var out ExecutionUsageObservation
	for i, dimension := range executionUsageDimensions(&out) {
		total := totals[i]
		dimension.Known, dimension.Unknown = total.Known, int(total.Unknown)
		for j, count := range total.Inclusions {
			if count == 0 {
				continue
			}
			if dimension.Inclusion == "" {
				dimension.Inclusion = meterInclusions[j]
			} else {
				dimension.Inclusion = "mixed"
			}
		}
		if dimension.Inclusion == "mixed" {
			dimension.Unknown++
		}
		if dimension.Unknown == 0 {
			dimension.Value = new(dimension.Known)
		}
	}
	return &out
}
