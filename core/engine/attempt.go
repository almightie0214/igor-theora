package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type attemptState struct {
	task                                      graph.Task
	compare                                   *compareMeta
	goalMerges                                []goalReviewMerge
	checkInput                                *checkFixInput
	modelTurn                                 *Role
	designModel                               *Role
	designWait                                *chatWait
	designPrior                               *designContinuation
	compareErr                                error
	worktree, branch, base, candidate, merged string
	assetManifest, assetRoot, assetDigest     string
	goalAssetText, reviewAssetRoot            string
	round                                     int
	packet                                    agent.PacketInput
	conversation                              *agent.Conversation
	reviewPrior                               *reviewContinuation
	priorTarget, budgetTarget                 codex.TargetAccount
	submit                                    *agent.Submit
	findings                                  []agent.Finding
	reviewDispositions                        []agent.Disposition
	feedback, gateOutput, question            string
	runID                                     int64
	stage                                     string
	gateReport                                gate.Report
	priorGate                                 *priorGate
	result                                    any
	usage                                     store.Usage
	validated                                 []mergeValidated
	continuedFrom                             int64
	budgetGrants                              int
	salvageBytes                              int
	spentTokens                               int
	spentDuration                             time.Duration
	packetContext                             string
	fromReview                                bool
	mergedGateDue                             bool
	outputOnly                                bool
	acceptedBases                             []string
	diffBases                                 []string
	entry, capturedHead                       string
	mergedTree                                *mergedTree
	conflictTree                              *mergedTree
	afterAbort                                *mergedNext
	headSyncedRound                           int
	syncHead                                  bool
	headNote                                  *headSyncNote
	headChecks                                []headSyncCheck
	captureSync                               *captureSyncNote
	packetBase                                string
	budgetFile                                string
	budgetCodeCommit                          string
	judgeInput                                *judgeInput
	lessons                                   string
	lanes                                     []*laneState
	job                                       *job
	gitExpected                               *taskGitState
	gitSubmitTree                             string
	gitChanged                                bool
	roundEnd                                  *attemptEnd
	choiceSource                              int64
	choiceGeneration                          int64
	choiceAdmission, choiceBlocked            bool
}

// Non-review rounds submit no dispositions; retain the last finding response.
func (a *attemptState) keepReviewDispositions() {
	if len(a.findings) > 0 && a.submit != nil && len(a.submit.Dispositions) > 0 {
		a.reviewDispositions = append([]agent.Disposition(nil), a.submit.Dispositions...)
	}
}

func (e *Engine) newAttempt(task graph.Task, prior *attemptState) *attemptState {
	if prior != nil {
		return prior
	}
	path, branch := e.taskTree(task, task.Attempt)
	a := &attemptState{task: task, round: 1, worktree: path, branch: branch}
	a.compare, a.compareErr = readCompare(task.Compare)
	return a
}

func (e *Engine) attempt(ctx context.Context, task graph.Task, prior *attemptState) outcome {
	return e.runAttempt(ctx, e.newAttempt(task, prior), prior == nil)
}

func (e *Engine) runAttemptStages(ctx context.Context, a *attemptState, prepare bool) error {
	var err error
	if prepare {
		err = e.stage(ctx, a, "prepare", func() error {
			if a.compareErr != nil {
				return a.compareErr
			}
			return e.prepare(ctx, a)
		})
	}
	for err == nil {
		if a.entry != "merge" {
			err = e.rounds(ctx, a)
		}
		if err != nil || a.compare != nil {
			break
		}
		err = e.stage(ctx, a, "merge", func() error { return e.merge(ctx, a) })
		result, ok := a.result.(*mergeResult)
		if !ok || result.Continue == nil || (failure(err) != graph.MergedGateFailed && failure(err) != graph.MergeConflict) || ctx.Err() != nil {
			break
		}
		if closeErr := e.closeStage(context.WithoutCancel(ctx), a, err, ""); closeErr != nil {
			err = closeErr
			break
		}
		if result.Continue.Kind == "conflict" {
			e.continueConflictRound(a)
		} else {
			a.gitExpected = nil
			e.continueMergedRound(a)
		}
		err = nil
	}
	return err
}

func (e *Engine) runAttempt(ctx context.Context, a *attemptState, prepare bool) outcome {
	if a.choiceSource != 0 {
		return e.returnAttempt(ctx, a)
	}
	err := e.runAttemptStages(ctx, a, prepare)
	// A wrapped control marker must not hide a recording or cleanup failure.
	if err == errAnswerWait && ctx.Err() == nil {
		return e.finishAnswerWait(ctx, a)
	}
	if err == nil && a.compare != nil {
		return outcome{event: graph.Event{Kind: graph.ReviewPassed, Commit: a.candidate}}
	}
	if a.merged != "" && err == nil {
		return outcome{event: graph.Event{Kind: graph.AttemptMerged, Commit: a.merged}}
	}
	if a.merged != "" {
		// Publication can outlive a failed FinishRun; keep the note for restart and never publish done without the result.
		a.merged = ""
		if result, ok := a.result.(*mergeResult); ok {
			result.PublicationUnknown = true
		}
		err = &agent.RunError{Failure: string(graph.Interrupted), Cause: err}
	}
	if err == nil {
		return outcome{event: graph.Event{Kind: graph.AttemptMerged, Commit: a.merged}}
	}
	if ctx.Err() != nil {
		err = &agent.RunError{Failure: string(graph.Interrupted), Cause: ctx.Err()}
	}
	return e.fail(ctx, a, err)
}

func (e *Engine) taskTree(task graph.Task, attempt int) (string, string) {
	name := fmt.Sprintf("%s--%s--a%d", task.GoalID, task.ID, attempt)
	return filepath.Join(e.deps.ProjectPath, ".theora", "worktrees", name), fmt.Sprintf("theora/%s/%s/a%d", task.GoalID, task.ID, attempt)
}

func (e *Engine) attemptOutputs(task graph.Task, attempt int) string {
	return filepath.Join(e.deps.ProjectPath, ".theora", "outputs", fmt.Sprintf("%s--%s--a%d", task.GoalID, task.ID, attempt))
}

func (e *Engine) rounds(ctx context.Context, a *attemptState) error {
	for {
		err := e.roundStages(ctx, a)
		if err == nil {
			return nil
		}
		kind := failure(err)
		if continuedCaptureConflict(kind, a.result) {
			if closeErr := e.closeStage(context.WithoutCancel(ctx), a, err, ""); closeErr != nil {
				return closeErr
			}
			e.continueConflictRound(a)
			continue
		}
		ordinary, _, countErr := e.attemptRoundCounts(ctx, a)
		if countErr != nil {
			return countErr
		}
		if kind != graph.GateFailed && kind != graph.ReviewRejected {
			return err
		}
		a.roundEnd = &attemptEnd{MaxFixRounds: e.settings().Limits.MaxFixRounds, OrdinaryRounds: ordinary}
		a.roundEnd.Consuming = ordinary >= a.roundEnd.MaxFixRounds
		if a.roundEnd.Consuming {
			return err
		}
		if closeErr := e.closeStage(ctx, a, err, ""); closeErr != nil {
			return closeErr
		}
		a.round++
		a.gitExpected = nil
		a.mergedGateDue = false
		a.continuedFrom, a.spentTokens, a.spentDuration = 0, 0, 0
		a.fromReview = kind == graph.ReviewRejected
		if kind == graph.GateFailed {
			a.keepReviewDispositions()
			a.packet.PriorFindings, a.packet.Dispositions = nil, nil
			a.feedback = agent.BuildRoundMessage(a.round, a.gateOutput, nil)
		} else {
			a.feedback = agent.BuildRoundMessage(a.round, "", a.findings)
		}
	}
}

func (e *Engine) openStage(ctx context.Context, a *attemptState, stage string) error {
	if stage == "implement" {
		a.reviewPrior = nil
	}
	if stage == "implement" {
		if err := e.prepareOpeningSync(ctx, a); err != nil {
			return err
		}
	}
	settings, err := e.modelTurnSettings(ctx, a, stage)
	if err != nil {
		return err
	}
	if a.job != nil {
		e.stageMu.Lock()
		defer e.stageMu.Unlock()
		a.job.mu.Lock()
		defer a.job.mu.Unlock()
		if a.job.switching || a.job.userStop {
			return context.Canceled
		}
		a.job.runSettings = settings
	}
	a.stage, a.result, a.usage, a.roundEnd = stage, nil, store.Usage{}, nil
	id, err := e.deps.Store.StartRun(ctx, store.Run{GoalID: a.task.GoalID, TaskID: a.task.ID,
		Attempt: a.task.Attempt, Round: a.round, Stage: stage, StartedAt: e.deps.Clock.Now(),
		Worktree: a.worktree, BaseCommit: a.base, CandidateCommit: a.candidate})
	if err != nil {
		return err
	}
	a.runID = id
	if a.job != nil {
		a.job.last = attemptRun{id: id, stage: stage, open: true, round: a.round, continuedFrom: a.continuedFrom}
		// The switch decision depends on the newly opened implement run.
		if stage == "implement" {
			e.Wake()
		}
	}
	e.deps.Logger.Info("stage started", "task", a.task.GoalID+"/"+a.task.ID, "run", id, "stage", stage)
	if err := e.recordModelStart(ctx, a, settings); err != nil {
		return err
	}
	if stage == "implement" && a.headNote != nil {
		note := a.headNote
		a.headNote = nil
		return e.writeNote(ctx, id, map[string]any{"head_sync": note})
	}
	return nil
}

func (e *Engine) stage(ctx context.Context, a *attemptState, stage string, execute func() error) error {
	if err := e.openStage(ctx, a, stage); err != nil {
		return err
	}
	if err := execute(); err != nil {
		return err
	}
	if stage == "implement" && e.holdFinishedImplement(a) {
		<-ctx.Done()
		return ctx.Err()
	}
	if stage == "review" && a.compare != nil {
		if _, err := e.deps.Git.CompareRef(ctx, a.task.GoalID, a.task.ID, a.candidate); err != nil {
			return err
		}
	}
	writeCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	return e.closeStage(writeCtx, a, nil, "")
}

func (e *Engine) holdFinishedImplement(a *attemptState) bool {
	if a.job == nil {
		return false
	}
	e.stageMu.Lock()
	a.job.mu.Lock()
	held := e.pendingSwitch()
	if held {
		a.job.held = true
	}
	a.job.mu.Unlock()
	e.stageMu.Unlock()
	if held {
		e.Wake()
	}
	return held
}

func (e *Engine) closeStage(ctx context.Context, a *attemptState, cause error, patch string) error {
	if a.job != nil {
		e.stageMu.Lock()
		defer e.stageMu.Unlock()
		a.job.mu.Lock()
		defer a.job.mu.Unlock()
		if a.job.switching && cause == nil && a.merged == "" {
			cause = context.Canceled
		}
	}
	if a.runID == 0 {
		return nil
	}
	data, err := stageResult(a, patch, cause)
	if err != nil {
		return err
	}
	data, err = assetStageResult(data, a)
	if err != nil {
		return err
	}
	status, kind := "succeeded", graph.Failure("")
	if cause != nil {
		status, kind = "failed", failure(cause)
		if kind == graph.Interrupted {
			status = "interrupted"
		}
	}
	if kind == graph.InternalError {
		data, err = withErrorField(data, cause)
		if err != nil {
			return err
		}
		e.deps.Logger.Warn("stage failed", "task", a.task.GoalID+"/"+a.task.ID, "run", a.runID, "stage", a.stage, "failure", kind, "error", cause.Error())
	}
	if err := e.deps.Store.FinishRun(ctx, a.runID, status, kind, string(data), a.usage, e.deps.Clock.Now()); err != nil {
		return err
	}
	if a.job != nil && a.job.last.id == a.runID {
		a.job.last.open = false
	}
	a.runID = 0
	e.Wake()
	return nil
}

func (a *attemptState) stageContinuationID() int64 {
	if a.stage == "implement" {
		return a.continuedFrom
	}
	if a.stage == "review" && a.reviewPrior != nil {
		return a.reviewPrior.runID
	}
	return 0
}

func stageResult(a *attemptState, patch string, cause error) ([]byte, error) {
	budget := budgetCause(cause)
	data, err := json.Marshal(a.result)
	if err != nil {
		return nil, fmt.Errorf("encode stage result: %w", err)
	}
	if id := a.stageContinuationID(); id != 0 {
		data, err = stageContinuation(data, id)
		if err != nil {
			return nil, err
		}
	}
	if a.stage == "implement" && a.outputOnly {
		data, err = withBoolField(data, "output_only")
		if err != nil {
			return nil, err
		}
	}
	data, err = heldStageResult(data, a, cause)
	if err != nil {
		return nil, err
	}
	if patch != "" || budget != "" {
		data, err = mergeResultFields(data, patch, budget, a.salvageBytes)
	}
	if err == nil {
		data, err = attemptAbortResult(data, a.afterAbort)
	}
	if err != nil {
		return nil, err
	}
	return attemptEndResult(data, a.roundEnd)
}

func attemptAbortResult(data []byte, next *mergedNext) ([]byte, error) {
	if next == nil {
		return data, nil
	}
	var value map[string]json.RawMessage
	if err := json.Unmarshal(data, &value); err != nil {
		return nil, err
	}
	if value == nil {
		value = map[string]json.RawMessage{}
	}
	value["after_abort"], _ = json.Marshal(next)
	return json.Marshal(value)
}

func heldStageResult(data []byte, a *attemptState, cause error) ([]byte, error) {
	if a.stage == "merge" && a.job != nil && a.job.held && failure(cause) == graph.Interrupted {
		return withBoolField(data, "held")
	}
	return data, nil
}

func withErrorField(data []byte, cause error) ([]byte, error) {
	var value map[string]json.RawMessage
	if err := json.Unmarshal(data, &value); err != nil {
		return nil, err
	}
	if value == nil {
		value = map[string]json.RawMessage{}
	}
	encoded, err := json.Marshal(cutRunes(cause.Error(), 2000))
	if err != nil {
		return nil, err
	}
	value["error"] = encoded
	return json.Marshal(value)
}

func withBoolField(data []byte, key string) ([]byte, error) {
	var value map[string]json.RawMessage
	if err := json.Unmarshal(data, &value); err != nil {
		return nil, err
	}
	if value == nil {
		value = map[string]json.RawMessage{}
	}
	value[key] = []byte("true")
	return json.Marshal(value)
}

func mergeResultFields(data []byte, patch, budget string, n int) ([]byte, error) {
	var value map[string]json.RawMessage
	if err := json.Unmarshal(data, &value); err != nil {
		return nil, err
	}
	if value == nil {
		value = make(map[string]json.RawMessage)
	}
	var err error
	if patch != "" {
		value["salvage_patch"], err = json.Marshal(patch)
		if err != nil {
			return nil, err
		}
	}
	if budget == "limit" {
		value["salvage_bytes"], _ = json.Marshal(n)
	}
	if budget != "" {
		value["budget"], err = json.Marshal(budget)
		if err != nil {
			return nil, err
		}
	}
	return json.Marshal(value)
}

func budgetCause(cause error) string {
	var run *agent.RunError
	if errors.As(cause, &run) {
		return run.Budget
	}
	return ""
}

func failure(err error) graph.Failure {
	var run *agent.RunError
	var conflict *gitops.ErrMergeConflict
	var moved *gitops.ErrBranchMoved
	switch {
	case isLineBudgetError(err):
		return graph.LineBudgetExceeded
	case errors.As(err, &run):
		return graph.Failure(run.Failure)
	case errors.Is(err, context.Canceled):
		return graph.Interrupted
	case errors.Is(err, gitops.ErrNothingToCommit):
		return graph.EmptyCandidate
	case errors.As(err, &conflict):
		return graph.MergeConflict
	case errors.As(err, &moved):
		return graph.MergeRaced
	default:
		return graph.InternalError
	}
}

func (e *Engine) fail(parent context.Context, a *attemptState, cause error) outcome {
	ctx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(parent), 30*time.Second)
	defer cancel()
	kind := failure(cause)
	failedRun := a.runID
	event, err := e.failureEvent(ctx, a, cause)
	if err != nil {
		return outcome{err: err}
	}
	if _, err = graph.Next(a.task, event); err != nil {
		return outcome{err: err}
	}
	patch := ""
	if !a.gitChanged && !event.LimitReached && kind != graph.LineBudgetExceeded && kind != graph.Interrupted && kind != graph.ProviderUnavailable && kind != graph.ProviderRejected && kind != graph.NeedsInput {
		if abortErr := e.abortConflict(ctx, a); abortErr != nil {
			return outcome{err: abortErr}
		}
	}
	// Interrupted work continues without salvage; provider failures are still salvaged (§4.4).
	if kind != graph.Interrupted && !a.gitChanged {
		patch, err = e.salvage(ctx, a)
	}
	err = errors.Join(err, e.closeStage(ctx, a, cause, patch))
	if kind == graph.ProviderRejected {
		e.providerMu.Lock()
		role := implementRole(a.task.GoalID)
		if a.stage == "review" {
			role = "reviewer"
		}
		model, _, _ := e.attemptRole(a, e.settings(), role)
		e.pauseAuth(a.task.GoalID+"/"+a.task.ID, failedRun, a.stage, cause, &model)
		e.providerMu.Unlock()
	}
	return e.failureChoice(parent, a, failedRun, outcome{event: event, err: err})
}

func (e *Engine) finish(ctx context.Context, a *attemptState) error {
	// The ref was confirmed under the merge mutex; another task may advance it again before cleanup finishes.
	cleanup, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	return errors.Join(os.RemoveAll(e.attemptOutputs(a.task, a.task.Attempt)), e.removeTaskTree(cleanup, a.worktree, a.branch))
}
