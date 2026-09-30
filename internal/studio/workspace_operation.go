package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

type WorkspaceOperationState string

const (
	WorkspaceOperationUnknown    WorkspaceOperationState = "unknown"
	WorkspaceOperationIncomplete WorkspaceOperationState = "incomplete"
	WorkspaceOperationCompleted  WorkspaceOperationState = "completed"
)

// WorkspaceOperationCommand binds an original operation to configured paths.
// Retained is selected by the authenticated work/Fix lineage, never by a model.
// Its allocation origin remains distinct from the operation's current origin.
type WorkspaceOperationCommand struct {
	Origin           WorktreeOrigin
	Repository, Root string
	Retained         *WorktreeReceipt
}

// Digest covers the command and exact original record bytes. It detects a stale
// observation; neither it nor Completed grants permission to mutate a workspace.
type WorkspaceOperationObservation struct {
	State            WorkspaceOperationState
	Digest           [32]byte
	Intent           *WorktreeReceipt
	Receipt          *WorktreeReceipt
	AdmissionPresent bool
}

// ObserveWorkspaceOperation binds Git evidence to the original operation's
// Studio admission fact. A predecessor's retained workspace does not make its
// earlier model admission an admission for this Run. Database errors are unknown,
// never proof that admission is absent; the Git digest remains the repair source.
func (s *Store) ObserveWorkspaceOperation(ctx context.Context, c WorkspaceOperationCommand) (WorkspaceOperationObservation, error) {
	out, err := ObserveWorkspaceOperation(ctx, c)
	if err != nil {
		return out, err
	}
	_, err = s.WorkExecutionManifest(ctx, c.Origin.Project, c.Origin.RunID)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	out.AdmissionPresent = true
	return out, nil
}

// ObserveWorkspaceOperation never creates a slot, receipt, branch or checkout.
// Missing records remain unknown, not proof that an executor never started.
func ObserveWorkspaceOperation(ctx context.Context, c WorkspaceOperationCommand) (WorkspaceOperationObservation, error) {
	out := WorkspaceOperationObservation{State: WorkspaceOperationUnknown}
	origin, slot, err := workspaceOperationSource(ctx, c)
	if err != nil {
		return out, err
	}
	if _, err = os.Lstat(slot); errors.Is(err, os.ErrNotExist) && c.Retained == nil {
		out.Digest = workspaceOperationDigest(c, nil, nil)
		return out, nil
	}
	if err != nil {
		return out, err
	}
	actual, err := physicalDirectory(slot)
	if err != nil || actual != slot {
		return out, errors.Join(ErrConflict, err)
	}
	intent, err := ReadWorktreeIntent(ctx, c.Repository, c.Root, origin)
	if errors.Is(err, os.ErrNotExist) && c.Retained == nil {
		if _, receiptErr := os.Lstat(filepath.Join(slot, "receipt.json")); !errors.Is(receiptErr, os.ErrNotExist) {
			return out, ErrConflict
		}
		out.Digest = workspaceOperationDigest(c, nil, nil)
		return out, nil
	}
	if err != nil {
		return out, err
	}
	intentRaw, err := workspaceOperationRecord(filepath.Join(slot, "intent.json"), intent)
	if err != nil {
		return out, err
	}
	out.Intent, out.State = &intent, WorkspaceOperationIncomplete
	out.Digest = workspaceOperationDigest(c, intentRaw, nil)
	return observeWorkspaceOperationReceipt(ctx, c, out, intentRaw)
}

func workspaceOperationSource(ctx context.Context, c WorkspaceOperationCommand) (WorktreeOrigin, string, error) {
	o := c.Origin
	if err := ctx.Err(); err != nil {
		return o, "", err
	}
	for _, value := range []string{o.Project, o.Goal, o.Task, o.WorkUnit, o.RunID, o.ClaimToken} {
		if !validKey(value) {
			return o, "", ErrConflict
		}
	}
	if o.Epoch <= 0 {
		return o, "", ErrConflict
	}
	common, err := gitPhysicalPath(ctx, c.Repository, "--git-common-dir")
	if err != nil {
		return o, "", err
	}
	root, err := physicalDirectory(c.Root)
	if err != nil || root != c.Root {
		return o, "", errors.Join(ErrConflict, err)
	}
	if w := c.Retained; w != nil {
		if w.Origin.Project != o.Project || w.Origin.Goal != o.Goal || w.Origin.Task != o.Task || w.GitRepository != c.Repository || w.CommonDir != common {
			return o, "", ErrConflict
		}
		o = w.Origin
		if w.Path != filepath.Join(root, worktreeOwner(common, o), "source") {
			return o, "", ErrConflict
		}
	}
	return o, filepath.Join(root, worktreeOwner(common, o)), nil
}

func observeWorkspaceOperationReceipt(ctx context.Context, c WorkspaceOperationCommand, out WorkspaceOperationObservation, intentRaw []byte) (WorkspaceOperationObservation, error) {
	path := filepath.Join(filepath.Dir(out.Intent.Path), "receipt.json")
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) && c.Retained == nil {
		return out, nil
	} else if err != nil {
		return out, err
	}
	w, err := ReadWorktreeReceipt(ctx, out.Intent.Path)
	if err != nil {
		return out, err
	}
	expected := *out.Intent
	expected.GitDir = w.GitDir
	if w != expected {
		return out, ErrConflict
	}
	if c.Retained != nil && w != *c.Retained {
		return out, ErrConflict
	}
	if err = ValidateWorktreeAllocation(ctx, w); err != nil {
		return out, err
	}
	raw, err := workspaceOperationRecord(path, w)
	if err != nil {
		return out, err
	}
	out.Receipt, out.State = &w, WorkspaceOperationCompleted
	out.Digest = workspaceOperationDigest(c, intentRaw, raw)
	return out, nil
}

func workspaceOperationRecord(path string, w WorktreeReceipt) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.Join(ErrConflict, err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	canonical, err := json.Marshal(w)
	if err != nil || !bytes.Equal(raw, append(canonical, '\n')) {
		return nil, errors.Join(ErrConflict, err)
	}
	return raw, nil
}

func workspaceOperationDigest(c WorkspaceOperationCommand, intent, receipt []byte) [32]byte {
	raw, _ := json.Marshal(struct {
		Command         WorkspaceOperationCommand
		Intent, Receipt []byte
	}{c, intent, receipt})
	return sha256.Sum256(raw)
}

// ReconcileWorkspaceOperation finishes only the original partial allocation.
// A completed receipt wins on duplicate/lost-response replay without invoking a
// lease. Every new effect requires both unchanged evidence and the live port.
func ReconcileWorkspaceOperation(ctx context.Context, c WorkspaceOperationCommand, expected [32]byte, port WorktreeLeasePort) (WorkspaceOperationObservation, error) {
	worktreeRecovery.Lock()
	defer worktreeRecovery.Unlock()
	out, err := ObserveWorkspaceOperation(ctx, c)
	if err != nil {
		return out, err
	}
	if out.State == WorkspaceOperationCompleted {
		intent, _ := json.Marshal(out.Intent)
		if expected != out.Digest && expected != workspaceOperationDigest(c, append(intent, '\n'), nil) {
			return out, ErrConflict
		}
		return out, nil
	}
	if out.State != WorkspaceOperationIncomplete || out.Digest != expected || port.Validate == nil || c.Retained != nil {
		return out, ErrConflict
	}
	intent := *out.Intent
	guard := WorktreeLeasePort{Validate: func(ctx context.Context, origin WorktreeOrigin, path string) error {
		if origin != intent.Origin || path != intent.Path {
			return ErrConflict
		}
		if err := port.Validate(ctx, origin, path); err != nil {
			return err
		}
		current, err := ObserveWorkspaceOperation(ctx, c)
		if err != nil || current.Digest != expected {
			return errors.Join(ErrConflict, err)
		}
		return nil
	}}
	if _, err = recoverWorktreeAllocation(ctx, intent, guard); err != nil {
		return out, err
	}
	return ObserveWorkspaceOperation(ctx, c)
}
