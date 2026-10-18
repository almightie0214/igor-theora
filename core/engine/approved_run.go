package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/store"
)

// Human approval is independent of model availability and Task execution slots.
// Only Tick owns the slot; an unfinished request remains durable across restart.
func (e *Engine) startApprovedRun(ctx context.Context) error {
	if e.approved != nil || e.switching != nil || e.stopping {
		return nil
	}
	requests, err := e.deps.Store.PendingRunRequests(ctx)
	if err != nil || len(requests) == 0 {
		return err
	}
	r := requests[0]
	timeout := e.settings().Limits.RunTimeout
	e.startBackground(ctx, &e.approved, &backgroundJob{runID: r.RunID}, func(workCtx context.Context) error {
		return e.runApproved(workCtx, r, timeout)
	})
	return nil
}

func (e *Engine) runApproved(ctx context.Context, r store.RunRequest, timeout time.Duration) error {
	result := store.RunResult{Exit: -1}
	err := e.deps.Store.RunRequestValid(ctx, r.Seq)
	switch {
	case errors.Is(err, store.ErrRunRequestExpired):
		result.Error = "expired"
	case err != nil:
		if ctx.Err() != nil {
			return nil
		}
		return err
	default:
		result = e.executeApproved(ctx, r, timeout)
	}
	// Shutdown interrupts the job, not the request. No result means the next
	// engine checks and executes it again, including after a forced switch.
	if ctx.Err() != nil {
		return nil
	}
	writeCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if err := e.deps.Store.RecordRunResult(writeCtx, r.Task, r.Seq, result); err != nil {
		return err
	}
	e.deps.Logger.Info(fmt.Sprintf("approved run %s/%s exit=%d duration=%s", r.Task.GoalID, r.Task.ID, result.Exit, time.Duration(result.DurationMS)*time.Millisecond),
		"task", r.Task.GoalID+"/"+r.Task.ID, "run", r.RunID, "stage", "approved_run")
	return nil
}

func (e *Engine) executeApproved(ctx context.Context, r store.RunRequest, timeout time.Duration) store.RunResult {
	result := store.RunResult{Exit: -1}
	info, err := os.Stat(r.Worktree)
	if os.IsNotExist(err) || (err == nil && !info.IsDir()) || r.Worktree == "" {
		result.Error = "worktree missing"
		return result
	}
	if err != nil {
		result.Error = fmt.Sprintf("inspect worktree: %v", err)
		return result
	}
	temp := e.runTemp(r.RunID, "approved")
	if err := os.MkdirAll(temp, 0700); err != nil {
		result.Error = fmt.Sprintf("create command temp: %v", err)
		return result
	}
	defer e.removeRunTemp(temp)
	if timeout == 0 {
		timeout = 15 * time.Minute
	}
	command, err := e.deps.ApprovedCommand(ctx, r.Worktree, r.Argv, gate.Options{Timeout: timeout, OutputLimit: 1 << 20,
		Env: map[string]string{"TMP": temp, "TEMP": temp, "TMPDIR": temp}})
	result.Exit, result.DurationMS = command.ExitCode, command.Duration.Milliseconds()
	if err != nil {
		result.Error = err.Error()
	}
	result.Output = approvedOutput(command)
	return result
}

// Reserve the exit status before clipping output, including already-capped
// stdout/stderr. Never split a UTF-8 character at the retained boundary.
func approvedOutput(command gate.CommandResult) string {
	tail := fmt.Sprintf("\n[exit %d]", command.ExitCode)
	text := strings.TrimSuffix(string(command.Stdout)+string(command.Stderr), "\n")
	limit := (64 << 10) - len(tail)
	atLeast := command.StdoutTruncated || command.StderrTruncated
	if len(text) <= limit && !atLeast {
		return text + tail
	}
	prefix := ""
	if atLeast {
		prefix = "at least "
	}
	kept := min(len(text), limit)
	for {
		for kept > 0 && kept < len(text) && !utf8.RuneStart(text[kept]) {
			kept--
		}
		count := len(text) - kept
		if atLeast {
			count++
		}
		marker := fmt.Sprintf("\n[truncated %s%d bytes]", prefix, count)
		next := max(0, limit-len(marker))
		if next >= kept {
			return text[:kept] + marker + tail
		}
		kept = next
	}
}
