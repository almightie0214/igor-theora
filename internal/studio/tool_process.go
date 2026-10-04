package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
)

// ToolEffectAuthority is an in-process composition capability, never model JSON.
// Workspace writes and native processes each carry their own current Flow guard;
// process fields are optional when Crew grants only file Tools.
type ToolEffectAuthority struct {
	Current             func(context.Context, ProcessApproval) error
	ProcessReady        func(context.Context, string) error
	WorkspaceWriteReady func(context.Context) error
	WithWorkspaceWrite  func(context.Context, string, func() (bool, error)) error
	Worktree            *WorktreeReceipt
	// WithEffect reserves shared effects for the entire native process lifetime.
	// The callback reports true only with settled native execution evidence.
	WithEffect func(context.Context, string, func() (bool, error)) error
}

func (s *Store) preflightProcessTool(ctx context.Context, c ToolCall, a *ToolEffectAuthority) error {
	if a == nil {
		return ErrProcessAuthority
	}
	_, err := s.authorizeProcess(ctx, processRequest{Lane: c.Lane, Run: c.Run, Invocation: c.Invocation, Call: c.ID, Executable: c.Executable, Args: c.Args, dispatch: c.dispatch}, processToolCurrent(c, *a), a.Worktree)
	return err
}

func (s *Store) dispatchProcessTool(ctx context.Context, c ToolCall, a ToolEffectAuthority) (ToolResult, error) {
	if _, err := s.authorizeTool(ctx, c); err != nil {
		return ToolResult{}, err
	}
	invalidateWorkspaceObservation(ctx)
	var p processReceipt
	execute := func() (bool, error) {
		var err error
		p, err = s.spawnProcess(ctx, processRequest{Lane: c.Lane, Run: c.Run, Invocation: c.Invocation, Call: c.ID, Executable: c.Executable, Args: c.Args, dispatch: c.dispatch}, processToolCurrent(c, a), a.Worktree)
		return p.Status == ToolSucceeded || p.Status == ToolFailed, err
	}
	var err error
	if a.WithEffect != nil {
		err = a.WithEffect(ctx, string(c.Run)+"-"+c.ID, execute)
	} else {
		_, err = execute()
	}
	if err != nil {
		return ToolResult{Run: c.Run, Invocation: c.Invocation, Call: c.ID, Status: p.Status}, err
	}
	return processToolResult(p), nil
}

// Bind readiness to this exact native call for preflight and every activation
// recheck. Approval alone cannot identify the operation being reauthorized.
func processToolCurrent(c ToolCall, a ToolEffectAuthority) func(context.Context, ProcessApproval) error {
	if a.Current == nil {
		return nil
	}
	return func(ctx context.Context, approval ProcessApproval) error {
		if a.ProcessReady != nil {
			if err := a.ProcessReady(ctx, string(c.Run)+"-"+c.ID); err != nil {
				return err
			}
		}
		return a.Current(ctx, approval)
	}
}
func (s *Store) nativeToolReceipt(ctx context.Context, run AgentRunID, tool ToolCall) (ToolResult, error) {
	var evidence durableToolEvidence
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		var err error
		evidence, err = loadStoredToolEvidence(ctx, tx, run, tool.ID)
		return err
	})
	if err != nil {
		return ToolResult{}, err
	}
	if (tool.Tool == "process.run") != (evidence.kind == "process") {
		return ToolResult{}, ErrConflict
	}
	return evidence.result, nil
}

func validateProcessDirectories(ctx context.Context, scope ExecutionScope, owned []*WorktreeReceipt) error {
	if err := processDirectory(scope.Scratch, false); err != nil {
		return err
	}
	if len(owned) == 0 || owned[0] == nil {
		return processDirectory(scope.Workspace, true)
	}
	r := owned[0]
	if r.Path != scope.Workspace {
		return ErrConflict
	}
	return validateOwnedWorktree(ctx, *r)
}

// Completion requires all lifecycle evidence; partial cleanup never promotes
// an interrupted effect to success or confirmed no-effect.
func settleNativeProcess(r *processReceipt) {
	// Termination proves resource cleanup, not completion of an interrupted
	// command's arbitrary effects. Preserve its unknown intent for reconciliation.
	if r.StopReason != "" {
		return
	}
	if !r.Activated || !r.Exited || !r.DrainComplete || !r.DescendantsCleared || r.WaitError != "" || r.SignalError != "" || r.DescendantError != "" {
		return
	}
	if r.Error != "" && r.Error != "production process reconciliation unavailable" {
		return
	}
	r.Error = ""
	r.Status = ToolSucceeded
	if r.ExitCode != 0 {
		r.Status = ToolFailed
	}
}

func processToolResult(p processReceipt) ToolResult {
	// Receipt metadata and bounded stdout/stderr remain distinguishable. Never
	// return a truncated JSON document or echo environment/approval internals.
	raw, _ := json.Marshal(struct {
		ExitCode  int    `json:"exit_code"`
		Stdout    string `json:"stdout"`
		Stderr    string `json:"stderr"`
		Truncated bool   `json:"truncated"`
		Error     string `json:"error,omitempty"`
	}{p.ExitCode, string(p.Stdout), string(p.Stderr), p.Truncated, p.Error})
	return ToolResult{Run: p.Run, Invocation: p.Invocation, Call: p.Call, Status: p.Status, Output: raw, Size: len(raw), Digest: sha256.Sum256(raw), Truncated: p.Truncated, Error: p.Error}
}
