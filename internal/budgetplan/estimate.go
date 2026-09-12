package budgetplan

import "math"

// Estimate calibrates each remaining activity against cited provider receipts.
// Its per-call floor is the mean actual input/output of those comparable calls.
// There is no global token allowance, per-checkpoint allowance or refill amount.
func Estimate(a Assessment, samples []Sample) (uint64, error) {
	known := make(map[string]Sample)
	for _, sample := range samples {
		known[sample.Invocation] = sample
	}
	seen := make(map[string]bool)
	for _, completed := range a.Completed {
		seen[completed] = true
	}
	var total uint64
	for _, work := range a.Remaining {
		if work.Work == "" || work.Basis == "" || work.Calls == 0 || seen[work.Work] {
			return 0, ErrInvalid
		}
		seen[work.Work] = true
		perCall, err := calibratedCall(work, known)
		if err != nil || perCall == 0 || math.MaxUint64/perCall < work.Calls {
			return 0, ErrInvalid
		}
		total, err = add(total, perCall*work.Calls)
		if err != nil {
			return 0, err
		}
	}
	if total == 0 {
		return 0, ErrInvalid
	}
	return total, nil
}

func calibratedCall(w WorkEstimate, known map[string]Sample) (uint64, error) {
	var input, output uint64
	seen := make(map[string]bool)
	for _, id := range w.Samples {
		sample, ok := known[id]
		if !ok || seen[id] {
			return 0, ErrInvalid
		}
		seen[id] = true
		var err error
		input, err = add(input, sample.Input)
		if err != nil {
			return 0, err
		}
		output, err = add(output, sample.Output)
		if err != nil {
			return 0, err
		}
	}
	if n := uint64(len(w.Samples)); n != 0 {
		input, output = input/n, output/n
	}
	return add(max(input, w.InputPerCall), max(output, w.OutputPerCall))
}
