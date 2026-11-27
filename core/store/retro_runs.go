package store

import "github.com/almightie0214/igor-theora/core/graph"

type retroGateKey struct {
	goal, task     string
	attempt, round int
}
type retroCommitKey struct{ goal, task, base, candidate string }

func candidateGates(runs []Run) map[int64]bool {
	merged := make(map[retroGateKey]bool)
	candidates := make(map[int64]bool)
	// Runs are in ID order. Seconds-resolution timestamps cannot distinguish
	// a candidate gate from a merged-tree gate opened after the merge run.
	for _, r := range runs {
		key := retroGateKey{r.GoalID, r.TaskID, r.Attempt, r.Round}
		if r.Stage == "merge" {
			merged[key] = true
		}
		if r.Stage == "gate" && !merged[key] {
			candidates[r.ID] = true
		}
	}
	return candidates
}

func (m Metrics) runMetrics(h retroHistory) {
	candidates := candidateGates(h.runs)
	m.gateMetrics(h, candidates)
	m.mergeWaits(h, candidates)
	usage := make(map[string]Usage)
	usageIDs := make(map[string][]int64)
	for _, r := range h.runs {
		if r.Stage == "grade" || !m.contains(r.StartedAt) {
			continue
		}
		m.auxMetrics(r, h.usage[r.ID])
		u := usage[r.Stage]
		u.Input += h.usage[r.ID].Input
		u.CachedInput += h.usage[r.ID].CachedInput
		usage[r.Stage] = u
		usageIDs[r.Stage] = append(usageIDs[r.Stage], r.ID)
		if r.Stage == "merge" && r.Status == "failed" && r.Failure != graph.StoppedCheck {
			m.add("merge_failed@"+string(r.Failure), 1, r.ID)
		}
	}
	for stage, u := range usage {
		pct := float64(0)
		if u.Input > 0 {
			pct = float64(u.CachedInput) / float64(u.Input) * 100
		}
		m.put("cached_pct@"+stage, pct, usageIDs[stage]...)
	}
}

func successfulCandidates(runs []Run, candidates map[int64]bool) map[retroCommitKey]bool {
	successes := make(map[retroCommitKey]bool)
	for _, r := range runs {
		if candidates[r.ID] && r.Status == "succeeded" {
			successes[retroCommitKey{r.GoalID, r.TaskID, r.BaseCommit, r.CandidateCommit}] = true
		}
	}
	return successes
}

func (m Metrics) gateMetrics(h retroHistory, candidates map[int64]bool) {
	successes := successfulCandidates(h.runs, candidates)
	tests := make(map[string]map[string]bool)
	testIDs := make(map[string][]int64)
	names := make(map[string]string)
	m.put("gate_flaky", 0)
	for _, r := range h.runs {
		if !m.contains(r.StartedAt) || h.tasks[r.GoalID+"/"+r.TaskID].reserved() {
			continue
		}
		if candidates[r.ID] && r.Failure == graph.GateFailed && successes[retroCommitKey{r.GoalID, r.TaskID, r.BaseCommit, r.CandidateCommit}] {
			m.add("gate_flaky", 1, r.ID)
		}
		if r.Status != "failed" || r.Failure == graph.StoppedCheck {
			continue
		}
		// Candidate checks store their failures on the review run.
		for _, item := range h.results[r.ID].FailureItems {
			label, ok := retroFailureLabel(item.Kind, item.Package, item.File, item.Test)
			if !ok || item.TestKey == "" {
				continue
			}
			key := item.TestKey
			names[key] = label
			if tests[key] == nil {
				tests[key] = make(map[string]bool)
			}
			tests[key][r.GoalID] = true
			testIDs[key] = append(testIDs[key], r.ID)
		}
	}
	for key, goals := range tests {
		if len(goals) >= 2 {
			m.put("test_failed_goals@"+names[key]+" ["+key+"]", float64(len(goals)), testIDs[key]...)
		}
	}
}

func retroFailureLabel(kind, pkg, file, test string) (string, bool) {
	switch kind {
	case "go_test":
		return pkg + " " + test, true
	case "junit":
		if file == "" {
			return test, true
		}
		return file + " " + test, true
	case "test":
		target := pkg
		if target == "" {
			target = file
		}
		if target == "" {
			return test, true
		}
		return target + " " + test, true
	default:
		return "", false
	}
}

func (m Metrics) mergeWaits(h retroHistory, candidates map[int64]bool) {
	var waits []retroSample
	for _, r := range h.runs {
		if r.Stage != "merge" || r.Status != "succeeded" || !m.contains(r.StartedAt) {
			continue
		}
		var gate Run
		for _, g := range h.tasks[r.GoalID+"/"+r.TaskID].runs {
			if candidates[g.ID] && g.Status == "succeeded" && g.Attempt == r.Attempt && g.ID < r.ID && g.CandidateCommit == r.CandidateCommit {
				gate = g
			}
		}
		if gate.ID != 0 && !gate.FinishedAt.IsZero() {
			waits = append(waits, retroSample{value: nonnegativeMinutes(r.StartedAt, gate.FinishedAt), ids: []int64{gate.ID, r.ID}})
		}
	}
	m.distribution("merge_wait_min", waits, false)
}

func (m Metrics) auxMetrics(r Run, tokens Usage) {
	switch r.Stage {
	case "curate", "design", "retro", "check", "wiki", "goal_review":
		if r.Status == "failed" {
			m.add("aux_failed@"+r.Stage, 1, r.ID)
		}
	}
	if r.Status == "interrupted" {
		m.add("interrupted@"+r.Stage, 1, r.ID)
	}
	m.add("tokens_m@"+r.Stage, (float64(tokens.Input)+float64(tokens.Output))/1e6, r.ID)
}
