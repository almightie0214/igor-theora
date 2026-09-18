//go:build windows && amd64

package studio

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func interruptedCaptureFixture(t *testing.T, loseReceipt bool) (ImplementationCommand, WorktreeLeasePort, string) {
	t.Helper()
	c, lease := implementationFixture(t)
	slot := implementationCaptureSlot(c)
	parent := filepath.Join(slot, "receipt.json")
	injected := false
	failing := WorktreeLeasePort{Validate: func(ctx context.Context, origin WorktreeOrigin, path string) error {
		if err := lease.Validate(ctx, origin, path); err != nil {
			return err
		}
		if loseReceipt {
			if _, err := os.Stat(gitOwnerStepPath(slot, "capture-tag", "receipt")); err == nil && !injected {
				injected = true
				return os.Mkdir(parent, 0700)
			}
		} else if _, err := os.Stat(parent); err == nil {
			injected = true
			return ErrConflict
		}
		return nil
	}}
	if _, err := CaptureImplementation(t.Context(), c, failing); err == nil || !injected {
		t.Fatal("capture did not reach the real persistence/cleanup boundary", err, injected)
	}
	if loseReceipt {
		if err := os.Remove(parent); err != nil { // Only the injected empty directory.
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(c.Worktree.GitDir, "index.lock")); err != nil {
		t.Fatal("original managed lock missing", err)
	}
	for _, name := range []string{"capture-tag", "capture-pin"} {
		e, found, err := readGitOwnerStep(slot, name)
		if err != nil || !found || !e.Process.Activated || e.Process.PID <= 0 || !e.Process.Exited || !e.Process.DescendantsCleared || !e.Process.DrainComplete {
			t.Fatal("fixture lacks real native child/Job completion", name, e, err)
		}
	}
	return c, lease, slot
}

type captureGitSnapshot struct {
	Head, Refs string
	Index      [32]byte
	Native     map[string][32]byte
}

func snapshotCaptureGit(t *testing.T, c ImplementationCommand, slot string) captureGitSnapshot {
	t.Helper()
	index, err := os.ReadFile(filepath.Join(c.Worktree.GitDir, "index"))
	if err != nil {
		t.Fatal(err)
	}
	out := captureGitSnapshot{Head: worktreeGit(t, c.Worktree.Path, "rev-parse", "HEAD"), Refs: worktreeGit(t, c.Worktree.GitRepository, "for-each-ref", "--format=%(refname) %(objectname)"), Index: sha256.Sum256(index), Native: map[string][32]byte{}}
	paths, err := filepath.Glob(filepath.Join(slot, "git-*.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		out.Native[filepath.Base(path)] = sha256.Sum256(raw)
	}
	return out
}

func TestCaptureManagedLockRecoveryUsesOriginalNativeReceipts(t *testing.T) {
	for _, loseReceipt := range []bool{false, true} {
		name := "cleanup_boundary"
		if loseReceipt {
			name = "capture_receipt_boundary"
		}
		t.Run(name, func(t *testing.T) {
			c, lease, slot := interruptedCaptureFixture(t, loseReceipt)
			before := snapshotCaptureGit(t, c, slot)
			for range 2 {
				observed, err := ObserveImplementationCapture(t.Context(), c)
				if err != nil || observed.EffectsSettled || observed.Remaining != "managed_index_lock" {
					t.Fatal("observation promoted cleanup to capture success", observed, err)
				}
			}
			ref, err := CaptureImplementation(t.Context(), c, lease)
			if err != nil {
				t.Fatal("proven owner remainder did not complete", err)
			}
			if _, err = os.Lstat(filepath.Join(c.Worktree.GitDir, "index.lock")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("exact managed lock was not removed", err)
			}
			observed, err := ObserveImplementationCapture(t.Context(), c)
			if err != nil || !observed.EffectsSettled || observed.Reference != ref || observed.Digest == ([32]byte{}) {
				t.Fatal("missing original capture completion", observed, err)
			}
			if after := snapshotCaptureGit(t, c, slot); !reflect.DeepEqual(before, after) {
				t.Fatal("recovery changed HEAD/index/refs or dispatched another child", before, after)
			}
		})
	}
}

func TestCaptureManagedLockRejectsUnprovenOrChangedCases(t *testing.T) {
	for _, kind := range []string{"live", "replaced", "native_receipt_missing", "authority_revoked", "cancelled", "claim_changed"} {
		t.Run(kind, func(t *testing.T) {
			c, lease, slot := interruptedCaptureFixture(t, false)
			lock := filepath.Join(c.Worktree.GitDir, "index.lock")
			ctx := t.Context()
			switch kind {
			case "live":
				f, err := openOwnedGitIndexLock(lock, false)
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
			case "replaced":
				raw, err := os.ReadFile(lock)
				if err != nil {
					t.Fatal(err)
				}
				if err = os.Rename(lock, lock+".original"); err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(lock, raw, 0600); err != nil {
					t.Fatal(err)
				}
			case "native_receipt_missing":
				path := gitOwnerStepPath(slot, "capture-pin", "receipt")
				if err := os.Rename(path, path+".lost"); err != nil {
					t.Fatal(err)
				}
			case "authority_revoked":
				lease.Validate = func(context.Context, WorktreeOrigin, string) error { return ErrConflict }
			case "cancelled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			case "claim_changed":
				c.Worktree.Origin.ClaimToken = "different-current-claim"
			}
			before := readCaptureLockFixture(t, lock)
			if _, err := CaptureImplementation(ctx, c, lease); err == nil {
				t.Fatal("unsafe owner action accepted", kind)
			}
			after := readCaptureLockFixture(t, lock)
			if !reflect.DeepEqual(before, after) {
				t.Fatal("unsafe action changed the lock", kind)
			}
		})
	}
}

func readCaptureLockFixture(t *testing.T, path string) []byte {
	t.Helper()
	f, err := inspectGitIndexLock(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	raw, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestCaptureCancellationAtMutationPreservesLock(t *testing.T) {
	c, lease, slot := interruptedCaptureFixture(t, false)
	lock := filepath.Join(c.Worktree.GitDir, "index.lock")
	before := readCaptureLockFixture(t, lock)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	current := lease.Validate
	lockChecks := 0
	lease.Validate = func(ctx context.Context, origin WorktreeOrigin, path string) error {
		if err := current(ctx, origin, path); err != nil {
			return err
		}
		if path == lock {
			lockChecks++
			if _, err := os.Stat(filepath.Join(slot, "receipt.json")); err == nil && lockChecks == 2 {
				cancel()
			}
		}
		return nil
	}
	if _, err := CaptureImplementation(ctx, c, lease); err == nil {
		t.Fatal("cancellation after authority validation allowed deletion")
	}
	if lockChecks != 2 {
		t.Fatal("fixture missed the final delete boundary", lockChecks)
	}
	if after := readCaptureLockFixture(t, lock); !reflect.DeepEqual(before, after) {
		t.Fatal("cancelled cleanup changed the lock")
	}
}

func TestCaptureCompletedReplayPreservesForeignReplacementLock(t *testing.T) {
	c, lease := implementationFixture(t)
	ref, err := CaptureImplementation(t.Context(), c, lease)
	if err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(c.Worktree.GitDir, "index.lock")
	if err = os.WriteFile(lock, []byte("foreign later owner"), 0600); err != nil {
		t.Fatal(err)
	}
	again, err := CaptureImplementation(t.Context(), c, lease)
	if err != nil || again != ref {
		t.Fatal("completed owner receipt did not replay", again, err)
	}
	raw, err := os.ReadFile(lock)
	if err != nil || string(raw) != "foreign later owner" {
		t.Fatal("receipt replay removed another owner's lock", err)
	}
}
