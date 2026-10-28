package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

type attemptRunResult struct {
	BaseCommit      string          `json:"base_commit"`
	CandidateCommit string          `json:"candidate_commit"`
	ContinuedFrom   int64           `json:"continued_from"`
	Output          string          `json:"output"`
	Findings        []agent.Finding `json:"findings"`
	Inherited       struct {
		PacketBase string `json:"packet_base"`
	} `json:"inherited"`
	Verdict      string              `json:"verdict"`
	Summary      string              `json:"summary"`
	Dispositions []agent.Disposition `json:"dispositions"`
	Adjacent     []agent.Adjacent    `json:"adjacent"`
	Question     string              `json:"question"`
	Continue     *mergedNext         `json:"continue"`
	AfterAbort   *mergedNext         `json:"after_abort"`
	Synced       *syncedTree         `json:"synced"`
}

func (e *Engine) readAttemptRuns(ctx context.Context, a *attemptState, runs []store.Run) (bool, error) {
	if err := e.initialReviewFindings(ctx, a); err != nil {
		return false, err
	}
	found := false
	var pending *store.Run
	var gates []store.Run
	for i, run := range runs {
		if pending != nil && !integrationGate(run) {
			if err := applyMergedNext(a, *pending, gates); err != nil {
				return false, err
			}
			pending, gates = nil, nil
		}
		if run.Stage == "merge" {
			copy := run
			pending = &copy
		}
		if integrationGate(run) {
			gates = append(gates, run)
		}
		hasRequest, err := e.readAttemptRun(ctx, a, run)
		if err != nil {
			return false, err
		}
		found = implementEntryRequest(runs[max(0, i-1)], run, found, hasRequest)
		if found && i+1 < len(runs) && runs[i+1].Round < run.Round {
			return false, fmt.Errorf("run %d bypassed implement with model request", runs[i+1].ID)
		}
	}
	if pending != nil {
		if err := applyMergedNext(a, *pending, gates); err != nil {
			return false, err
		}
	}
	return found, nil
}

func implementEntryRequest(previous, current store.Run, previousFound, currentFound bool) bool {
	// Empty restart runs share a conversation only inside the same implement round.
	return currentFound || previousFound && current.Stage == "implement" && previous.Stage == "implement" && current.Round == previous.Round
}

func (e *Engine) initialReviewFindings(ctx context.Context, a *attemptState) error {
	value, err := e.taskGoalReview(ctx, a.task)
	if err != nil {
		return err
	}
	if value != nil && value.Needs == "fix" {
		a.findings = value.Findings
	}
	return nil
}

func (e *Engine) readAttemptRun(ctx context.Context, a *attemptState, run store.Run) (bool, error) {
	var value attemptRunResult
	if run.Result != "" {
		if err := json.Unmarshal([]byte(run.Result), &value); err != nil {
			return false, fmt.Errorf("parse run %d result: %w", run.ID, err)
		}
	}
	// Review events are read only when review is the selected restart entry; a damaged conversation starts fresh rather than resetting the Task.
	if run.Stage == "review" {
		return false, applyAttemptResult(a, run, value)
	}
	events, err := e.deps.Store.Events(ctx, run.ID)
	if err != nil {
		return false, err
	}
	if err := e.readOpeningHead(ctx, a, run, events); err != nil {
		return false, err
	}
	if err := applyHeadSync(a, run, events); err != nil {
		return false, err
	}
	if integrationGate(run) {
		if err := e.checkIntegrationGateMetadata(a, run); err != nil {
			return false, err
		}
	} else if err := applyAttemptResult(a, run, value); err != nil {
		return false, err
	}
	if err := e.readRunNotes(ctx, a, run, events); err != nil {
		return false, err
	}
	if run.Stage != "implement" {
		return false, nil
	}
	found, err := readImplementConversation(a, events)
	if err != nil {
		return false, err
	}
	if run.Round == a.round {
		tokens, duration, err := stageSpent(run, events, skipsFirstInput(run, events), &a.budgetTarget)
		if err != nil {
			return false, err
		}
		a.spentTokens += tokens
		a.spentDuration += duration
	} else {
		a.budgetTarget = lastResponseTarget(events, a.budgetTarget)
	}
	return found, nil
}

func (e *Engine) readRunNotes(ctx context.Context, a *attemptState, run store.Run, events []store.Event) error {
	for _, event := range events {
		if !json.Valid([]byte(event.Payload)) {
			return fmt.Errorf("invalid event JSON in run %d", run.ID)
		}
	}
	if err := e.operatorAnswer(ctx, a, run.ID); err != nil {
		return err
	}
	if run.Stage == "merge" {
		values, err := readMergeValidated(events)
		if err != nil {
			return err
		}
		a.validated = append(a.validated, values...)
	}
	return nil
}

func (e *Engine) checkIntegrationGateMetadata(a *attemptState, run store.Run) error {
	path := filepath.Join(e.deps.ProjectPath, ".theora", "worktrees", "integration")
	if run.Worktree != path || run.CandidateCommit != a.candidate || run.BaseCommit != a.base {
		return fmt.Errorf("integration gate %d metadata mismatch", run.ID)
	}
	if run.Status == "succeeded" {
		a.mergedGateDue = false
	}
	return nil
}

func checkAttemptMetadata(a *attemptState, run store.Run, value attemptRunResult) error {
	if run.Worktree != a.worktree {
		return fmt.Errorf("run %d worktree mismatch", run.ID)
	}
	if run.Stage == "prepare" {
		a.base = value.BaseCommit
		a.packetBase = a.base
		if value.Inherited.PacketBase != "" {
			a.acceptedBases = append(a.acceptedBases, value.Inherited.PacketBase)
		}
	} else if run.BaseCommit != a.base {
		return fmt.Errorf("run %d base mismatch", run.ID)
	}
	if run.CandidateCommit != a.candidate {
		return fmt.Errorf("run %d candidate mismatch", run.ID)
	}
	return nil
}

func applyAttemptResult(a *attemptState, run store.Run, value attemptRunResult) error {
	if err := checkAttemptMetadata(a, run, value); err != nil {
		return err
	}
	if value.AfterAbort != nil {
		a.base, a.candidate = value.AfterAbort.Base, value.AfterAbort.Candidate
		a.afterAbort = value.AfterAbort
		return nil
	}
	switch run.Stage {
	case "capture":
		return applyCaptureResult(a, run, value)
	case "gate":
		a.mergedGateDue = false
		a.gateOutput, a.fromReview = value.Output, false
		a.keepReviewDispositions()
	case "review":
		a.mergedGateDue = false
		if value.Verdict != "" {
			a.findings, a.fromReview = value.Findings, true
		}
	case "implement":
		if value.Summary != "" {
			a.submit = &agent.Submit{Summary: value.Summary, Dispositions: value.Dispositions, Adjacent: value.Adjacent}
		}
		if value.Question != "" {
			a.question = value.Question
		}
	}
	return nil
}

func readImplementConversation(a *attemptState, events []store.Event) (bool, error) {
	conversation, found, err := conversationFromEvents(events)
	if err != nil {
		return false, err
	}
	if found {
		if len(conversation.Items) == 0 {
			return false, fmt.Errorf("implement packet missing")
		}
		item := conversation.Items[0]
		at := strings.LastIndex(item.Text, "\n# Finish\n")
		valid := item.Kind == "message" && item.Role == "user" && strings.HasPrefix(item.Text, "# Goal\n")
		if !valid || at < 0 || !packetNamesBase(item.Text, append([]string{a.packetBase}, a.acceptedBases...)) {
			return false, fmt.Errorf("invalid implement packet")
		}
		a.conversation, a.packetContext = conversation, item.Text[:at]
		a.priorTarget = lastResponseTarget(events, a.priorTarget)
	}
	return found, nil
}

func (e *Engine) carryEarlierBudget(ctx context.Context, a *attemptState, runs []store.Run) error {
	for _, run := range runs {
		if run.Stage != "implement" {
			continue
		}
		var value attemptRunResult
		if run.Result != "" {
			if err := json.Unmarshal([]byte(run.Result), &value); err != nil {
				return err
			}
		}
		events, err := e.deps.Store.Events(ctx, run.ID)
		if err != nil {
			return err
		}
		tokens, duration, err := stageSpent(run, events, skipsFirstInput(run, events), &a.budgetTarget)
		if err != nil {
			return err
		}
		if run.Round == a.round {
			a.spentTokens += tokens
			a.spentDuration += duration
		}
	}
	return nil
}

type reviewContinuation struct {
	conversation *agent.Conversation
	target       codex.TargetAccount
	runID        int64
	message      string
	tokens       int
	duration     time.Duration
}

func (e *Engine) readReviewContinuation(ctx context.Context, a *attemptState, runs []store.Run) {
	prior, runID, err := e.reviewContinuationFromRuns(ctx, a, runs)
	if err != nil {
		e.deps.Logger.Warn("review starts fresh", "task", a.task.GoalID+"/"+a.task.ID, "attempt", a.task.Attempt, "run", runID, "stage", "review", "reason", err.Error())
		return
	}
	a.reviewPrior = prior
}

func (e *Engine) reviewContinuationFromRuns(ctx context.Context, a *attemptState, runs []store.Run) (*reviewContinuation, int64, error) {
	start := len(runs)
	// A durable completed verdict is a boundary, not an interrupted conversation; re-review uses the findings it produced, not its old packet.
	for start > 0 && runs[start-1].Stage == "review" && runs[start-1].Round == a.round && unfinishedReview(runs[start-1]) {
		start--
	}
	prior := &reviewContinuation{}
	var sourceEvents []store.Event
	var budgetTarget codex.TargetAccount
	for _, run := range runs[start:] {
		events, err := e.deps.Store.Events(ctx, run.ID)
		if err != nil {
			return nil, run.ID, err
		}
		for _, event := range events {
			if event.Kind == agent.ModelResponse {
				prior.runID, prior.message = run.ID, restartText(run.Failure, "reviewer")
				sourceEvents = events
				break
			}
		}
		tokens, duration, err := stageSpent(run, events, skipsFirstInput(run, events) || continuedNote(events) != 0, &budgetTarget)
		if err != nil {
			return nil, run.ID, err
		}
		prior.tokens += tokens
		prior.duration += duration
	}
	if prior.runID == 0 {
		return nil, 0, nil
	}
	conversation, err := readReviewConversation(a, sourceEvents)
	if err != nil {
		return nil, prior.runID, err
	}
	prior.conversation, prior.target = conversation, lastResponseTarget(sourceEvents, codex.TargetAccount{})
	return prior, prior.runID, nil
}

func unfinishedReview(run store.Run) bool {
	var value attemptRunResult
	// Results are already validated; a verdict ends the segment even when cancellation left the status interrupted.
	return sameAsInterrupted(run) && json.Unmarshal(normalizeResult(run.Result), &value) == nil && value.Verdict == ""
}

func readReviewConversation(a *attemptState, events []store.Event) (*agent.Conversation, error) {
	conversation, found, err := conversationFromEvents(events)
	if err != nil {
		return nil, err
	}
	if !found || len(conversation.Items) == 0 {
		return nil, fmt.Errorf("review packet missing")
	}
	item := conversation.Items[0]
	if item.Kind != "message" || item.Role != "user" || !strings.Contains(item.Text, fmt.Sprintf("\nDiff: %s..%s\n", a.base, a.candidate)) {
		return nil, fmt.Errorf("review packet diff mismatch")
	}
	return conversation, nil
}

func lastResponseTarget(events []store.Event, initial codex.TargetAccount) codex.TargetAccount {
	for _, event := range events {
		if event.Kind == agent.ModelResponse {
			var response codex.Response
			if json.Unmarshal([]byte(event.Payload), &response) == nil && !response.Refresh {
				initial = response.Target()
			}
		}
	}
	return initial
}

func eventUsage(runID int64, payload string) (codex.Usage, error) {
	var response codex.Response
	if err := json.Unmarshal([]byte(payload), &response); err != nil {
		return codex.Usage{}, fmt.Errorf("parse run %d usage: %w", runID, err)
	}
	usage := response.Usage
	if usage.Input < 0 || usage.CachedInput < 0 || usage.CachedInput > usage.Input || usage.Output < 0 {
		return codex.Usage{}, fmt.Errorf("invalid usage in run %d", runID)
	}
	return usage, nil
}

func skipsFirstInput(run store.Run, events []store.Event) bool {
	if continuedID(run) != 0 {
		return true
	}
	var value struct {
		OutputOnly bool `json:"output_only"`
	}
	if json.Unmarshal([]byte(run.Result), &value) == nil && value.OutputOnly {
		return true
	}
	return outputOnlyEvent(events)
}

func outputOnlyEvent(events []store.Event) bool {
	for _, event := range events {
		if event.Kind != "note" {
			continue
		}
		var note struct {
			OutputOnly bool `json:"output_only"`
		}
		if json.Unmarshal([]byte(event.Payload), &note) == nil && note.OutputOnly {
			return true
		}
	}
	return false
}

func stageSpent(run store.Run, events []store.Event, continued bool, prior ...*codex.TargetAccount) (int, time.Duration, error) {
	events, err := executionEvents(run.ID, events)
	if err != nil {
		return 0, 0, err
	}
	var target codex.TargetAccount
	if len(prior) > 0 {
		target = *prior[0]
	}
	tokens := 0
	first := true
	delta, afterCompaction := false, false
	for _, event := range events {
		if event.Kind == agent.ModelRequest {
			var request codex.Request
			if err := json.Unmarshal([]byte(event.Payload), &request); err != nil {
				return 0, 0, fmt.Errorf("parse run %d request: %w", run.ID, err)
			}
			delta = agent.CheckpointRequest(request)
			continue
		}
		if event.Kind != agent.ModelResponse {
			continue
		}
		usage, err := eventUsage(run.ID, event.Payload)
		if err != nil {
			return 0, 0, err
		}
		var response codex.Response
		_ = json.Unmarshal([]byte(event.Payload), &response)
		changed := target.Changed(response.Target())
		target = response.Target()
		tokens += usage.Output
		if !delta && !afterCompaction && (!continued || !first) && !changed {
			tokens += usage.Input - usage.CachedInput
		}
		if !delta {
			first = false
		}
		afterCompaction = delta
		delta = false
	}
	if len(prior) > 0 {
		*prior[0] = target
	}
	duration, err := implementDuration(run, events)
	return tokens, duration, err
}

func executionEvents(runID int64, events []store.Event) ([]store.Event, error) {
	kept := make([]store.Event, 0, len(events))
	for _, event := range events {
		if !json.Valid([]byte(event.Payload)) {
			return nil, fmt.Errorf("invalid event JSON in run %d", runID)
		}
		if event.Kind == agent.ModelRequest || event.Kind == agent.ModelResponse {
			var value struct{ Refresh bool }
			if err := json.Unmarshal([]byte(event.Payload), &value); err != nil {
				return nil, fmt.Errorf("parse run %d execution event: %w", runID, err)
			}
			if value.Refresh {
				continue
			}
		}
		kept = append(kept, event)
	}
	return kept, nil
}

func implementDuration(run store.Run, events []store.Event) (time.Duration, error) {
	events, err := executionEvents(run.ID, events)
	if err != nil {
		return 0, err
	}
	for i := len(events) - 1; i >= 0; i-- {
		if events[i].Kind == agent.Note && !run.FinishedAt.IsZero() {
			var note struct {
				Wait *store.AnswerWait `json:"answer_wait"`
			}
			if err := json.Unmarshal([]byte(events[i].Payload), &note); err != nil {
				return 0, err
			}
			if note.Wait != nil {
				duration := run.FinishedAt.Sub(run.StartedAt)
				if duration < 0 {
					return 0, fmt.Errorf("answer wait ends before run %d", run.ID)
				}
				return duration, nil
			}
		}
		switch events[i].Kind {
		case agent.ModelRequest, agent.ModelResponse, agent.ToolCall, agent.ToolResult:
			duration := events[i].At.Sub(run.StartedAt)
			if duration < 0 {
				return 0, fmt.Errorf("events precede run %d", run.ID)
			}
			return duration, nil
		}
	}
	return 0, nil
}
