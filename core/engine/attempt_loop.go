package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// detectAttemptLoop compares the current durable-shaped result to this execution's history.
func (e *Engine) detectAttemptLoop(ctx context.Context, a *attemptState, cause error) (*attemptEnd, error) {
	if ctx.Err() != nil || a.runID == 0 {
		return nil, ctx.Err()
	}
	data, err := stageResult(a, "", cause)
	if err != nil {
		return nil, err
	}
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &a.task.Attempt)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(runs, func(r store.Run) bool { return r.ID == a.runID })
	if i < 0 {
		return nil, fmt.Errorf("loop source run %d missing", a.runID)
	}
	current := runs[i]
	current.Result, current.Failure, current.Status = string(data), failure(cause), "failed"
	return attemptLoop(runs[:i], current)
}

func attemptLoop(runs []store.Run, current store.Run) (*attemptEnd, error) {
	switch current.Failure {
	case graph.ReviewRejected:
		return reviewLoop(runs, current)
	case graph.GateFailed, graph.MergedGateFailed:
		return gateLoop(previousGateFailure(runs, current.Round), current)
	case graph.ConflictUnresolved:
		return conflictLoop(runs, current), nil
	default:
		return nil, nil
	}
}

type reviewLoopEvidence struct {
	Finding  int    `json:"finding"`
	Previous int    `json:"previous_finding"`
	Original int    `json:"original_finding"`
	Summary  string `json:"summary"`
}

func reviewLoop(runs []store.Run, current store.Run) (*attemptEnd, error) {
	var now attemptRunResult
	if err := json.Unmarshal(normalizeResult(current.Result), &now); err != nil {
		return nil, err
	}
	previous, err := readReviewLineage(runs, 0)
	if err != nil || previous.runID == 0 {
		return nil, err
	}
	original, err := readReviewLineage(runs, previous.runID)
	if err != nil {
		return nil, err
	}
	var evidence []reviewLoopEvidence
	for i, finding := range now.Findings {
		k := finding.Reraises
		if finding.Severity != "blocking" || !blockingFinding(previous.findings, k) {
			continue
		}
		j := previous.findings[k-1].Reraises
		if blockingFinding(original.findings, j) {
			evidence = append(evidence, reviewLoopEvidence{i + 1, k, j, finding.Summary})
		}
	}
	if len(evidence) == 0 {
		return nil, nil
	}
	return &attemptEnd{Loop: "review", Evidence: evidence}, nil
}

func blockingFinding(findings []agent.Finding, n int) bool {
	return n > 0 && n <= len(findings) && findings[n-1].Severity == "blocking"
}

// Only the last terminal root in each earlier fix round can end that round.
// Integration gates are selected by their owning merge, never by a rerun row alone.
// A stage a person stopped is not a repeated failure, so it is never the comparison partner.
func previousGateFailure(runs []store.Run, round int) store.Run {
	seen := map[int]bool{}
	for i := len(runs) - 1; i >= 0; i-- {
		r := runs[i]
		if r.Round >= round || seen[r.Round] || !store.AttemptExecutionRoot(r) || sameAsInterrupted(r) || r.Status == "running" || r.Failure == graph.StoppedCheck {
			continue
		}
		seen[r.Round] = true
		if r.Failure == graph.GateFailed && (r.Stage == "gate" || r.Stage == "review") {
			return r
		}
		if next := mergeContinue(r); next != nil {
			return gateRunByID(runs, next.GateRun)
		}
	}
	return store.Run{}
}

func gateRunByID(runs []store.Run, id int64) store.Run {
	for _, r := range runs {
		if r.ID == id && integrationGate(r) && (r.Failure == graph.MergedGateFailed || r.Failure == graph.StoppedCheck) {
			return r
		}
	}
	return store.Run{}
}

type gateRepeatEvidence struct {
	Kind    string `json:"kind"`
	Key     string `json:"key"`
	Summary string `json:"summary"`
}

func failureLoopKey(item gate.FailureItem) string {
	if item.TestKey != "" {
		return item.TestKey
	}
	return item.Key
}

func gateLoop(previous, current store.Run) (*attemptEnd, error) {
	var old, now attemptRunResult
	if err := json.Unmarshal(normalizeResult(previous.Result), &old); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(normalizeResult(current.Result), &now); err != nil {
		return nil, err
	}
	for _, item := range now.FailureItems {
		if item.Key == "" {
			continue
		}
		id := failureLoopKey(item)
		if slices.ContainsFunc(old.FailureItems, func(prior gate.FailureItem) bool {
			return prior.Key != "" && failureLoopKey(prior) == id
		}) {
			// Keep the exact stored identity, but never copy an unbounded test
			// name or argv into the failure-choice model's initial request.
			target := item.Package
			if target == "" {
				target = item.File
			}
			summary := fmt.Sprintf("%q exit=%d %s %s", item.Argv, item.ExitCode, target, item.Test)
			evidence := []gateRepeatEvidence{{item.Kind, id, cutRunes(summary, 1200)}}
			return &attemptEnd{Loop: "gate", Evidence: evidence}, nil
		}
	}
	return nil, nil
}

func conflictLoop(runs []store.Run, current store.Run) *attemptEnd {
	next := conflictContinue(current)
	if next == nil {
		return nil
	}
	for i := len(runs) - 1; i >= 0; i-- {
		r := runs[i]
		if !store.AttemptExecutionRoot(r) || r.Round > current.Round {
			continue
		}
		if r.Stage == "capture" && r.Status == "succeeded" {
			return nil
		}
		if r.Round == current.Round {
			continue
		}
		if prior := conflictContinue(r); prior != nil {
			return repeatedMarkers(prior, next)
		}
	}
	return nil
}

func repeatedMarkers(prior, next *mergedNext) *attemptEnd {
	if prior.Kind != "conflict_unresolved" || next.Kind != "conflict_unresolved" {
		return nil
	}
	var files []string
	for _, marker := range next.Markers {
		if slices.ContainsFunc(prior.Markers, func(other conflictMarker) bool { return other.File == marker.File }) {
			files = append(files, marker.File)
		}
	}
	if len(files) == 0 {
		return nil
	}
	return &attemptEnd{Loop: "conflict", Evidence: files}
}

func fixRoundEnd(run store.Run) bool {
	if run.Status != "failed" {
		return false
	}
	if run.Stage == "merge" {
		return run.Failure == graph.StoppedCheck && mergeContinue(run) != nil
	}
	return (run.Stage == "gate" || run.Stage == "review") &&
		(run.Failure == graph.GateFailed || run.Failure == graph.ReviewRejected || run.Failure == graph.StoppedCheck)
}

func loopEnd(run store.Run) bool {
	var value attemptRunResult
	return run.Status == "failed" && json.Unmarshal(normalizeResult(run.Result), &value) == nil && value.AttemptEnd != nil && value.AttemptEnd.Loop != ""
}

func previousRoundRun(runs []store.Run, round int) (store.Run, bool) {
	if round <= 1 {
		return store.Run{}, false
	}
	for i := len(runs) - 1; i >= 0; i-- {
		r := runs[i]
		if r.Round >= round || !store.AttemptExecutionRoot(r) || sameAsInterrupted(r) || r.Status == "running" {
			continue
		}
		return r, true
	}
	return store.Run{}, false
}

func (e *Engine) restoreRoundFeedback(a *attemptState, runs []store.Run) error {
	if a.entry != "implement" {
		return nil
	}
	r, ok := previousRoundRun(runs, a.round)
	if !ok {
		return nil
	}
	return e.restoreFailureFeedback(a, r, runs)
}

func (e *Engine) restoreFailureFeedback(a *attemptState, r store.Run, runs []store.Run) error {
	switch {
	case r.Failure == graph.ReviewRejected:
		a.fromReview = true
		a.feedback = agent.BuildRoundMessage(a.round, "", a.findings)
	case r.Failure == graph.StoppedCheck:
		return e.restoreStoppedFeedback(a, r, runs)
	case r.Failure == graph.GateFailed:
		var value struct {
			Output string           `json:"output"`
			Checks *candidateChecks `json:"candidate_checks"`
		}
		if err := json.Unmarshal(normalizeResult(r.Result), &value); err != nil {
			return err
		}
		a.gateOutput = value.Output
		if value.Checks != nil {
			a.gateOutput = value.Checks.Output
		}
		a.feedback = agent.BuildRoundMessage(a.round, a.gateOutput, nil)
	case conflictContinue(r) != nil:
		if err := applyConflictNext(a, r); err != nil {
			return err
		}
		a.feedback = conflictRoundMessage(a.round, a.conflictTree.Next)
	case mergeContinue(r) != nil:
		next := mergeContinue(r)
		gateRun := gateRunByID(runs, next.GateRun)
		var value attemptRunResult
		if err := json.Unmarshal(normalizeResult(gateRun.Result), &value); err != nil {
			return err
		}
		a.mergedTree = &mergedTree{Next: *next, PreviousBase: r.BaseCommit, PreviousCandidate: r.CandidateCommit, Output: value.Output, Round: r.Round}
		a.mergedGateDue = true
		a.feedback = mergedRoundMessage(a.round, a.mergedTree)
	}
	return nil
}

// A round a person stopped hands back where it stopped, never the merged-tree or plain gate message: submitting
// unchanged would stop again. A stopped merged-tree gate continues from that merged tree through continueMergedRound.
func (e *Engine) restoreStoppedFeedback(a *attemptState, r store.Run, runs []store.Run) error {
	var value struct {
		Output  string             `json:"output"`
		Stopped *gate.StoppedCheck `json:"stopped"`
		Checks  *candidateChecks   `json:"candidate_checks"`
	}
	if err := json.Unmarshal(normalizeResult(r.Result), &value); err != nil {
		return err
	}
	stopped := value.Stopped
	if next := mergeContinue(r); next != nil {
		gateRun := gateRunByID(runs, next.GateRun)
		var gateVal struct {
			Output  string             `json:"output"`
			Stopped *gate.StoppedCheck `json:"stopped"`
		}
		if err := json.Unmarshal(normalizeResult(gateRun.Result), &gateVal); err != nil {
			return err
		}
		if stopped == nil {
			stopped = gateVal.Stopped
		}
		a.mergedTree = &mergedTree{Next: *next, PreviousBase: r.BaseCommit, PreviousCandidate: r.CandidateCommit, Output: gateVal.Output, Round: r.Round}
		e.continueMergedRound(a)
		a.feedback = stoppedRoundMessage(a.round, stopped, a.gateOutput)
		return nil
	}
	output := value.Output
	if value.Checks != nil {
		output = value.Checks.Output
	}
	a.gateOutput = output
	a.feedback = stoppedRoundMessage(a.round, stopped, output)
	return nil
}

type reviewLineage struct {
	runID        int64
	findings     []agent.Finding
	dispositions []agent.Disposition
}

// Runs are in Store.Runs order for the current execution. A nonzero cutoff excludes that row and later rows.
func readReviewLineage(runs []store.Run, before int64) (reviewLineage, error) {
	var lineage reviewLineage
	for i := len(runs) - 1; i >= 0; i-- {
		run := runs[i]
		if before != 0 && run.ID >= before || !store.AttemptExecutionRoot(run) {
			continue
		}
		switch run.Stage {
		case "implement":
			if run.Status == "running" || len(lineage.dispositions) != 0 {
				continue
			}
			submit, err := storedImplementSubmit(run)
			if err != nil {
				return reviewLineage{}, err
			}
			if submit != nil {
				lineage.dispositions = submit.Dispositions
			}
		case "review":
			verdict := acceptedReviewVerdict(run)
			if verdict == "" {
				continue
			}
			var value attemptRunResult
			if err := json.Unmarshal(normalizeResult(run.Result), &value); err != nil {
				return reviewLineage{}, fmt.Errorf("decode review run %d: %w", run.ID, err)
			}
			if value.Verdict == verdict {
				lineage.runID, lineage.findings = run.ID, value.Findings
				return lineage, nil
			}
		}
	}
	return lineage, nil
}

func acceptedReviewVerdict(run store.Run) string {
	switch {
	case run.Status == "succeeded":
		return "pass"
	case run.Status == "failed" && run.Failure == graph.ReviewRejected:
		return "changes_requested"
	default:
		return ""
	}
}

func (e *Engine) attemptReviewLineage(ctx context.Context, task graph.Task, runs []store.Run, before int64) (reviewLineage, error) {
	lineage, err := readReviewLineage(runs, before)
	if err != nil || lineage.runID != 0 {
		return lineage, err
	}
	// The initial Goal fix answers the Goal review until the first Task verdict, even if candidate checks delayed it.
	value, err := e.taskGoalReview(ctx, task)
	if value != nil && value.Needs == "fix" {
		lineage.findings = value.Findings
	}
	return lineage, err
}

func (e *Engine) reviewPriorPacket(ctx context.Context, a *attemptState) error {
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &a.task.Attempt)
	if err != nil {
		return err
	}
	lineage, err := e.attemptReviewLineage(ctx, a.task, runs, a.runID)
	if err != nil {
		return err
	}
	a.packet.PriorFindings, a.packet.Dispositions = lineage.findings, nil
	if len(lineage.findings) > 0 {
		a.packet.Dispositions = lineage.dispositions
	}
	return nil
}
