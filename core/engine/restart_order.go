package engine

import (
	"encoding/json"
	"fmt"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func continuedNote(events []store.Event) int64 {
	var id int64
	for _, event := range events {
		if event.Kind != "note" {
			continue
		}
		var note struct {
			ContinuedFrom int64 `json:"continued_from"`
		}
		if json.Unmarshal([]byte(event.Payload), &note) == nil && note.ContinuedFrom != 0 {
			id = note.ContinuedFrom
		}
	}
	return id
}

// A repeated prepare can follow a non-consuming failure or a reset of this attempt; only the latest prepare describes the current worktree.
func latestPrepareIndex(runs []store.Run) int {
	start := 0
	for i, run := range runs {
		if run.Stage == "prepare" {
			start = i
		}
	}
	return start
}

func checkImplementOrder(runs []store.Run) error {
	ordered := make([]store.Run, 0, len(runs))
	for i, run := range runs {
		if integrationGate(run) {
			if i == 0 || run.Round != runs[i-1].Round || (runs[i-1].Stage != "merge" && !integrationGate(runs[i-1])) {
				return fmt.Errorf("integration gate %d outside merge", run.ID)
			}
			continue
		}
		ordered = append(ordered, run)
	}
	return checkOrderedRuns(ordered)
}

func checkOrderedRuns(runs []store.Run) error {
	for i, run := range runs {
		if run.Round < 1 {
			return fmt.Errorf("invalid round in run %d", run.ID)
		}
		if i == 0 {
			if run.Stage != "prepare" || run.Round != 1 {
				return fmt.Errorf("attempt does not start with prepare")
			}
			continue
		}
		prev := runs[i-1]
		if !validAttemptStep(prev, run) {
			return fmt.Errorf("run order mismatch at %d (%s after %s)", run.ID, run.Stage, prev.Stage)
		}
		if err := checkRunLink(runs, i); err != nil {
			return err
		}
	}
	return nil
}

func checkRunLink(runs []store.Run, i int) error {
	run, prev := runs[i], runs[i-1]
	var value attemptRunResult
	if run.Result != "" {
		if err := json.Unmarshal([]byte(run.Result), &value); err != nil {
			return fmt.Errorf("parse run %d result: %w", run.ID, err)
		}
	}
	if err := checkReviewLink(runs, i, value.ContinuedFrom); err != nil {
		return err
	}
	if prev.Stage == "implement" && run.Round < prev.Round {
		trigger, err := fixTrigger(runs[:i])
		if err != nil || trigger.Round != run.Round || (trigger.Stage != run.Stage && !(trigger.Stage == "review" && run.Stage == "gate")) {
			return fmt.Errorf("run %d has no fix trigger", run.ID)
		}
	}
	return checkCaptureLink(runs, i)
}

func checkCaptureLink(runs []store.Run, i int) error {
	run, prev := runs[i], runs[i-1]
	if run.Stage == "review" && prev.Stage == "capture" && !captureWithoutGate(prev) && !unchangedReviewFix(runs[:i]) {
		return fmt.Errorf("run %d review skipped gate outside unchanged review fix", run.ID)
	}
	if run.Stage == "merge" && prev.Stage == "capture" && !unchangedMergedFix(runs[:i]) {
		return fmt.Errorf("run %d merge skipped gate and review outside unchanged merged fix", run.ID)
	}
	return nil
}

func captureWithoutGate(run store.Run) bool {
	var value struct {
		Gate string `json:"gate"`
	}
	return run.Stage == "capture" && json.Unmarshal([]byte(run.Result), &value) == nil && value.Gate == "absent"
}

func unchangedMergedFix(runs []store.Run) bool {
	capture := runs[len(runs)-1]
	var value struct {
		Candidate string `json:"candidate_commit"`
		Unchanged bool   `json:"unchanged"`
		Skipped   string `json:"skipped"`
	}
	if json.Unmarshal([]byte(capture.Result), &value) != nil || !value.Unchanged || value.Skipped != "gate_review_unchanged_after_merged_gate" || value.Candidate != capture.CandidateCommit {
		return false
	}
	for i := len(runs) - 2; i >= 0; i-- {
		run := runs[i]
		switch run.Stage {
		case "merge":
			next := mergeContinue(run)
			return next != nil && run.Round+1 == capture.Round && next.Candidate == value.Candidate && succeededCandidate(runs[:i], run.CandidateCommit)
		case "gate", "review", "prepare":
			return false
		}
	}
	return false
}

func unchangedReviewFix(runs []store.Run) bool {
	capture := runs[len(runs)-1]
	var value attemptRunResult
	if json.Unmarshal([]byte(capture.Result), &value) != nil || value.CandidateCommit != capture.CandidateCommit || !succeededCandidate(runs, value.CandidateCommit) {
		return false
	}
	for i := len(runs) - 2; i >= 0; i-- {
		switch runs[i].Stage {
		case "review":
			return runs[i].Failure == graph.ReviewRejected
		case "gate", "prepare":
			return false
		}
	}
	return false
}

func checkReviewLink(runs []store.Run, i int, id int64) error {
	if runs[i].Stage != "review" {
		return checkContinuedLink(runs[i], runs[i-1], id)
	}
	if id == 0 {
		return nil
	}
	run := runs[i]
	for j := i - 1; j >= 0 && runs[j].Stage == "review" && runs[j].Round == run.Round; j-- {
		if runs[j].ID == id {
			return nil
		}
	}
	return fmt.Errorf("run %d review continuation link mismatch", run.ID)
}

func checkContinuedLink(run, prev store.Run, id int64) error {
	if id == 0 {
		return nil
	}
	if run.Stage != "implement" || prev.Stage != "implement" || run.Round != prev.Round || id != prev.ID {
		return fmt.Errorf("run %d continuation link mismatch", run.ID)
	}
	return nil
}

func sameAsInterrupted(run store.Run) bool {
	return run.Status == "interrupted" || providerFailure(run)
}

func validAttemptStep(prev, run store.Run) bool {
	if run.Stage == "implement" {
		return validImplementStep(prev, run)
	}
	if (run.Stage == "gate" || run.Stage == "review") && prev.Stage == "implement" && run.Round+1 == prev.Round {
		return sameAsInterrupted(prev)
	}
	if run.Round != prev.Round {
		return false
	}
	// Review re-entry can require a fresh gate when the recorded inspection inputs have changed.
	if run.Stage == "gate" && prev.Stage == "review" {
		return true
	}
	if run.Stage == "review" && captureWithoutGate(prev) && prev.Status == "succeeded" {
		return true
	}
	return validStageStep(prev, run)
}

func validStageStep(prev, run store.Run) bool {
	if integrationGate(run) {
		return prev.Stage == "merge" || integrationGate(prev)
	}
	if integrationGate(prev) {
		return run.Stage == "merge"
	}
	if run.Stage == prev.Stage {
		switch run.Stage {
		case "capture", "gate", "review", "merge":
			return true
		}
		return false
	}
	if prev.Status != "succeeded" {
		return false
	}
	switch run.Stage {
	case "capture":
		return prev.Stage == "implement"
	case "gate":
		return prev.Stage == "capture"
	case "review":
		return prev.Stage == "gate" || prev.Stage == "capture" && run.Round >= 2
	case "merge":
		return prev.Stage == "review" || prev.Stage == "capture" && run.Round >= 2
	}
	return false
}

func validImplementStep(prev, run store.Run) bool {
	if run.Round == prev.Round {
		switch prev.Stage {
		case "prepare":
			return prev.Status == "succeeded"
		case "merge":
			return prev.Failure == graph.NeedsInput
		case "implement":
			// Startup selects by stage and events, not failure: a process can die after FinishRun and before capture or the task transition.
			return prev.Status == "succeeded" || prev.Status == "interrupted" || prev.Status == "failed"
		}
	}
	if run.Round != prev.Round+1 {
		return false
	}
	if conflictContinue(prev) != nil {
		return true
	}
	switch prev.Stage {
	case "gate":
		return prev.Failure == graph.GateFailed
	case "review":
		return prev.Failure == graph.ReviewRejected
	case "merge":
		return mergeContinue(prev) != nil
	}
	return false
}
