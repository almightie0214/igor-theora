package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
)

// A Git step is part of its existing owner's intent directory. It is not a
// scheduler or a second operation ledger. An intent without its native receipt
// never authorizes another child, including when HEAD happens to look unchanged.
type gitOwnerStep struct {
	Worktree    WorktreeReceipt
	Slot, Name  string
	Repository  string
	Args        []string
	Environment []string
}

type gitOwnerProcessIntent struct {
	Step    gitOwnerStep
	Process processReceipt
}

type gitOwnerProcessReceipt struct {
	Intent  [32]byte
	Process processReceipt
}

// ErrGitOwnerUnknown preserves the original operation and its holds. Callers
// can project this specific owner uncertainty without stopping unrelated work.
var ErrGitOwnerUnknown = errors.New("Git owner process is unproven; preserve the original operation")

func runGitOwnerStep(ctx context.Context, step gitOwnerStep, lease WorktreeLeasePort) (PreparationGitEvidence, error) {
	if err := validateGitOwnerStep(ctx, step, lease); err != nil {
		return PreparationGitEvidence{}, err
	}
	prior, found, err := readGitOwnerStep(step.Slot, step.Name)
	if err != nil {
		return PreparationGitEvidence{}, err
	}
	if found {
		if !reflect.DeepEqual(prior.Step, step) {
			return PreparationGitEvidence{}, ErrConflict
		}
		result, err := gitOwnerProcessResult(prior.Step, prior.Process)
		if err != nil && gitOwnerProcessSettled(prior.Process) {
			// An authenticated recorded failure requires owner action. It is not
			// a new infrastructure outage or permission to repeat the command.
			return result, errors.Join(ErrConflict, err)
		}
		return result, err
	}
	intent, err := newGitOwnerProcessIntent(ctx, step)
	if err != nil {
		return PreparationGitEvidence{}, err
	}
	if err = writeCandidateRecord(gitOwnerStepPath(step.Slot, step.Name, "intent"), intent); err != nil {
		return PreparationGitEvidence{}, err
	}
	p := intent.Process
	if err = validateGitOwnerStep(ctx, step, lease); err != nil {
		p.Status, p.Error = ToolFailed, err.Error()
	} else {
		current, e := processExecutable(p.Executable)
		if e != nil || current != p.ExecutableDigest {
			p.Status, p.Error = ToolFailed, "Git executable changed before dispatch"
		} else {
			executeProcess(ctx, processRequest{Executable: p.Executable, Args: gitOwnerArguments(ctx, step)}, &p)
		}
	}
	return retainExecutedGitOwnerStep(step, intent, p)
}

func retainExecutedGitOwnerStep(step gitOwnerStep, intent gitOwnerProcessIntent, p processReceipt) (PreparationGitEvidence, error) {
	result := gitOwnerProcessReceipt{Intent: gitOwnerIntentDigest(intent), Process: p}
	// Native completion evidence survives cancellation; it grants no fresh effect.
	if err := writeCandidateRecord(gitOwnerStepPath(step.Slot, step.Name, "receipt"), result); err != nil {
		return PreparationGitEvidence{}, errors.Join(ErrGitOwnerUnknown, err, processCleanupError(p))
	}
	evidence, resultErr := gitOwnerProcessResult(step, p)
	return evidence, errors.Join(resultErr, processCleanupError(p))
}

type gitOwnerStepEvidence struct {
	Step    gitOwnerStep
	Process processReceipt
}

func readGitOwnerStep(slot, name string) (gitOwnerStepEvidence, bool, error) {
	var out gitOwnerStepEvidence
	raw, err := os.ReadFile(gitOwnerStepPath(slot, name, "intent"))
	if errors.Is(err, os.ErrNotExist) {
		if _, receiptErr := os.Lstat(gitOwnerStepPath(slot, name, "receipt")); !errors.Is(receiptErr, os.ErrNotExist) {
			return out, false, ErrConflict
		}
		return out, false, nil
	}
	var intent gitOwnerProcessIntent
	if err != nil || json.Unmarshal(raw, &intent) != nil || intent.Step.Slot != slot || intent.Step.Name != name {
		return out, false, errors.Join(ErrConflict, err)
	}
	raw, err = os.ReadFile(gitOwnerStepPath(slot, name, "receipt"))
	if err != nil {
		return out, true, errors.Join(ErrGitOwnerUnknown, err)
	}
	var receipt gitOwnerProcessReceipt
	if json.Unmarshal(raw, &receipt) != nil || receipt.Intent != gitOwnerIntentDigest(intent) || !sameGitOwnerProcess(intent.Process, receipt.Process) {
		return out, true, ErrConflict
	}
	return gitOwnerStepEvidence{Step: intent.Step, Process: receipt.Process}, true, nil
}

func sameGitOwnerProcess(a, b processReceipt) bool {
	return a.Dispatch != "" && a.Dispatch == b.Dispatch && a.RequestDigest == b.RequestDigest &&
		a.Executable == b.Executable && a.ExecutableDigest == b.ExecutableDigest &&
		a.Workspace == b.Workspace && a.Scratch == b.Scratch && reflect.DeepEqual(a.Environment, b.Environment)
}

func gitOwnerProcessResult(step gitOwnerStep, p processReceipt) (PreparationGitEvidence, error) {
	e := PreparationGitEvidence{Operation: step.Name, Args: step.Args, Stdout: p.Stdout, Stderr: p.Stderr, ExitCode: p.ExitCode, Started: p.Activated, Completed: p.Exited && gitOwnerProcessSettled(p)}
	if !gitOwnerProcessSettled(p) {
		return e, ErrGitOwnerUnknown
	}
	if !p.Activated || p.ExitCode != 0 || p.StopReason != "" || p.Truncated {
		return e, fmt.Errorf("Git %s did not succeed: %s %s", step.Name, p.Error, p.Stderr)
	}
	return e, nil
}

func gitOwnerProcessSettled(p processReceipt) bool {
	if !p.Activated && p.PID == 0 {
		return p.Status == ToolFailed && p.SignalError == "" && p.WaitError == ""
	}
	return p.Exited && p.DescendantsCleared && p.DrainComplete && p.SignalError == "" && p.WaitError == "" && p.DescendantError == ""
}

func validateGitOwnerStep(ctx context.Context, step gitOwnerStep, lease WorktreeLeasePort) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if lease.Validate == nil || !validKey(step.Name) || filepath.Base(step.Name) != step.Name || step.Name == "." || step.Name == ".." {
		return ErrConflict
	}
	if physical, err := physicalDirectory(step.Slot); err != nil || physical != step.Slot {
		return errors.Join(ErrConflict, err)
	}
	if err := lease.Validate(ctx, step.Worktree.Origin, step.Worktree.Path); err != nil {
		return fmt.Errorf("Git owner workspace authority %q: %w", step.Worktree.Path, err)
	}
	if err := lease.Validate(ctx, step.Worktree.Origin, step.Slot); err != nil {
		return fmt.Errorf("Git owner receipt authority %q: %w", step.Slot, err)
	}
	return nil
}

func newGitOwnerProcessIntent(ctx context.Context, step gitOwnerStep) (gitOwnerProcessIntent, error) {
	intent := gitOwnerProcessIntent{Step: step}
	cmd := newWorktreeGitCommand(ctx, step.Repository, step.Args...)
	exe, err := filepath.Abs(cmd.Path)
	if err != nil {
		return intent, err
	}
	digest, err := processExecutable(exe)
	if err != nil {
		return intent, err
	}
	env, err := processEnvironment()
	if err != nil {
		return intent, err
	}
	// Only Git's path/configuration inputs are inherited, never provider secrets or
	// arbitrary GIT_* overrides. TMP is owned by the original operation.
	for _, key := range []string{"PATH", "HOME", "USERPROFILE", "HOMEDRIVE", "HOMEPATH", "COMSPEC"} {
		if value, ok := os.LookupEnv(key); ok {
			env = append(env, key+"="+value)
		}
	}
	env = append(env, "TMP="+step.Slot, "TEMP="+step.Slot, "GIT_TERMINAL_PROMPT=0", "GIT_NO_REPLACE_OBJECTS=1", "GIT_NO_LAZY_FETCH=1", "GIT_OPTIONAL_LOCKS=0")
	env = append(env, step.Environment...)
	raw, err := json.Marshal(step)
	if err != nil {
		return intent, err
	}
	dispatch, err := newID("git")
	if err != nil {
		return intent, err
	}
	intent.Process = processReceipt{Dispatch: dispatch, Workspace: step.Worktree.Path, Scratch: step.Slot, Executable: exe, ExecutableDigest: digest, RequestDigest: sha256.Sum256(raw), Environment: env, Status: ToolEffectUnknown, OutputLimit: 32 * 1024 * 1024}
	return intent, nil
}

func gitOwnerArguments(ctx context.Context, step gitOwnerStep) []string {
	cmd := newWorktreeGitCommand(ctx, step.Repository, step.Args...)
	return append([]string{"-c", "maintenance.auto=false", "-c", "gc.auto=0"}, cmd.Args[1:]...)
}

func gitOwnerIntentDigest(intent gitOwnerProcessIntent) [32]byte {
	raw, _ := json.Marshal(intent)
	return sha256.Sum256(raw)
}

func gitOwnerStepPath(slot, name, kind string) string {
	return filepath.Join(slot, "git-"+name+"-"+kind+".json")
}

func gitOwnerCommand(ctx context.Context, step gitOwnerStep, lease WorktreeLeasePort) (string, error) {
	e, err := runGitOwnerStep(ctx, step, lease)
	return strings.TrimSpace(string(e.Stdout)), err
}
