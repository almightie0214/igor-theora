package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func implementEntry(a *attemptState) bool {
	return a == nil || a.entry == "" || a.entry == "implement"
}

func (e *Engine) readyEntry(ctx context.Context, task graph.Task) (*attemptState, error) {
	for _, entry := range []func(context.Context, graph.Task) (*attemptState, error){e.attemptReturnEntry, e.pendingMerge, e.grantedLinesEntry, e.answeredImplement, e.providerEntry} {
		prior, err := entry(ctx, task)
		if err != nil || prior != nil {
			return prior, err
		}
	}
	return nil, nil
}

// Filter before allocating slots so a deferred gate cannot displace a fresh implementation.
func (e *Engine) switchCandidates(ctx context.Context, candidates []graph.TaskRef) ([]graph.TaskRef, error) {
	if !e.pendingSwitch() {
		return candidates, nil
	}
	var out []graph.TaskRef
	for _, r := range candidates {
		if r.ID == "goal-review" {
			continue
		}
		task, err := e.deps.Store.Task(ctx, r)
		if err != nil {
			return nil, err
		}
		prior := e.continued[taskKey{r.GoalID, r.ID}]
		if prior == nil {
			if task.Status == graph.Paused {
				prior, err = e.restartAttempt(ctx, task)
			} else {
				prior, err = e.readyEntry(ctx, task)
			}
			if err != nil {
				if err = e.choiceEntryError(task, err); err != nil {
					return nil, err
				}
				continue
			}
		}
		if implementEntry(prior) {
			out = append(out, r)
		}
	}
	return out, nil
}

func stageContinuation(data []byte, id int64) ([]byte, error) {
	var value map[string]json.RawMessage
	if err := json.Unmarshal(data, &value); err != nil {
		return nil, err
	}
	if value == nil {
		value = make(map[string]json.RawMessage)
	}
	value["continued_from"], _ = json.Marshal(id)
	return json.Marshal(value)
}

func (e *Engine) interruptOpenRuns(ctx context.Context, task graph.Task) error {
	runs, err := e.deps.Store.OpenRuns(ctx, ref(task))
	if err != nil {
		return err
	}
	for _, run := range runs {
		data := run.Result
		// The provenance note is written before any request, so a process death before FinishRun still keeps the output-only first-response budget rule.
		events, readErr := e.deps.Store.Events(ctx, run.ID)
		if readErr == nil && (run.Stage == "implement" || run.Stage == "review") {
			if id := continuedNote(events); id != 0 {
				encoded, err := stageContinuation(normalizeResult(data), id)
				if err != nil {
					return err
				}
				data = string(encoded)
			}
			if outputOnlyEvent(events) {
				encoded, err := withBoolField(normalizeResult(data), "output_only")
				if err != nil {
					return err
				}
				data = string(encoded)
			}
		}
		if err := e.deps.Store.FinishRun(ctx, run.ID, "interrupted", graph.Interrupted, data, store.Usage{}, e.deps.Clock.Now()); err != nil {
			return err
		}
	}
	return nil
}

// A missing run result becomes JSON null so field updates can be recorded after a process death before FinishRun.
func normalizeResult(data string) []byte {
	if data == "" {
		return []byte("null")
	}
	return []byte(data)
}

func (e *Engine) restartAttempt(ctx context.Context, task graph.Task) (*attemptState, error) {
	if a, err := e.attemptReturnEntry(ctx, task); a != nil || err != nil {
		return a, err
	}
	return e.restartStages(ctx, task)
}

func (e *Engine) restartStages(ctx context.Context, task graph.Task) (*attemptState, error) {
	runs, err := e.runsAfterRetry(ctx, task)
	if err != nil {
		return nil, err
	}
	runs = currentAttemptRuns(runs, task.Attempt)
	last, proceed, err := restartLast(task, runs)
	if err != nil || !proceed {
		return nil, err
	}
	a := e.newAttempt(task, nil)
	if a.compareErr != nil {
		return nil, a.compareErr
	}
	a.round = last.Round
	start := latestPrepareIndex(runs)
	if err := checkImplementOrder(runs[start:]); err != nil {
		return nil, err
	}
	if err := e.historyBefore(ctx, a, runs[start].ID); err != nil {
		return nil, err
	}
	found, err := e.readAttemptRuns(ctx, a, runs[start:])
	if err != nil {
		return nil, err
	}
	chain, err := e.unansweredImplement(ctx, runs[start:])
	if err != nil {
		return nil, err
	}
	if err := e.recountContinued(ctx, a, runs, last, found, chain != nil); err != nil {
		return nil, err
	}
	if a.base == "" {
		return nil, fmt.Errorf("prepare base missing")
	}
	if err := e.taskPacket(ctx, a); err != nil {
		return nil, err
	}
	if err := e.restartTaskGit(ctx, a, last); err != nil {
		return nil, err
	}
	if err := e.selectRestartEntry(ctx, a, runs[start:], found); err != nil {
		return nil, err
	}
	appendRestartHead(a, last)
	if err := e.restartReady(ctx, a, last, found, chain != nil); err != nil {
		return nil, err
	}
	a.syncHead = a.headNote == nil
	return a, e.laneRestart(ctx, a)
}

func restartLast(task graph.Task, runs []store.Run) (store.Run, bool, error) {
	if len(runs) == 0 {
		if task.Status == graph.Paused {
			return store.Run{}, false, nil
		}
		return store.Run{}, false, fmt.Errorf("no current attempt runs")
	}
	last := runs[len(runs)-1]
	return last, last.Stage != "prepare", nil
}

func (e *Engine) recountContinued(ctx context.Context, a *attemptState, runs []store.Run, last store.Run, found, chain bool) error {
	if last.Stage != "implement" || (!found && !chain) {
		return nil
	}
	// Recount the full ordered attempt so target comparisons cross prepare runs.
	a.spentTokens, a.spentDuration, a.budgetTarget = 0, 0, codex.TargetAccount{}
	return e.carryEarlierBudget(ctx, a, runs)
}

func taskAttemptRuns(runs []store.Run) []store.Run {
	attemptRuns := runs[:0]
	for _, run := range runs {
		if run.Stage != "maestro" {
			attemptRuns = append(attemptRuns, run)
		}
	}
	return attemptRuns
}

func selectImplementEntry(a *attemptState, last store.Run, found bool) {
	if (last.Failure == graph.NeedsInput || budgetLimit(last)) && a.packet.Operator != nil {
		if budgetLimit(last) {
			applyBudgetOperator(a, last.ID)
		} else {
			applyOperator(a, last.ID)
		}
		return
	}
	if found {
		a.continuedFrom, a.feedback = last.ID, restartText(last.Failure, "implementer")
		if a.fromReview && len(a.findings) > 0 {
			// Submit validation reads finding obligations from RoundMessage, so retain them without opening another round or adding a Round title.
			_, findings, _ := strings.Cut(agent.BuildRoundMessage(a.round, "", a.findings), "\n")
			a.feedback += "\n" + findings
		}
	} else if a.round == 1 {
		a.conversation, a.packetContext = nil, ""
		a.spentTokens, a.spentDuration = 0, 0
	} else {
		a.feedback = agent.BuildRoundMessage(a.round, a.gateOutput, nil)
		if a.fromReview {
			a.feedback = agent.BuildRoundMessage(a.round, "", a.findings)
		}
	}
}

func restartText(kind graph.Failure, role string) string {
	message := restartMessage
	if role == "reviewer" {
		message = reviewRestartMessage
	}
	if kind == graph.ProviderUnavailable || kind == graph.ProviderRejected {
		message = strings.Replace(message, "프로세스가 재시작됐다.", "provider 요청이 실패해 run이 끝났다("+string(kind)+").", 1)
	}
	return message
}

func (e *Engine) checkRestartTree(ctx context.Context, a *attemptState) error {
	info, err := os.Stat(a.worktree)
	if err != nil {
		if pathErr, ok := err.(*os.PathError); ok {
			err = pathErr.Err
		}
		return fmt.Errorf("worktree missing: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("worktree is not a directory")
	}
	owner, err := os.ReadFile(a.worktree + ".owner")
	if err != nil {
		if pathErr, ok := err.(*os.PathError); ok {
			err = pathErr.Err
		}
		return fmt.Errorf("worktree owner missing: %w", err)
	}
	if strings.TrimSpace(string(owner)) != a.branch {
		return fmt.Errorf("worktree owner branch mismatch")
	}
	if _, err := e.repo(ctx, a.branch); err != nil {
		return fmt.Errorf("task branch missing: %w", err)
	}
	return e.checkHeadSync(ctx, a)
}
