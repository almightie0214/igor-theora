package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func implementationFixture(t *testing.T) (ImplementationCommand, WorktreeLeasePort) {
	t.Helper()
	c, port := worktreeFixture(t)
	r, err := AllocateWorktree(context.Background(), c, port)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(r.Path, "source.txt"), []byte("implementation"), 0600); err != nil {
		t.Fatal(err)
	}
	worktreeGit(t, r.Path, "add", "source.txt")
	worktreeGit(t, r.Path, "-c", "user.name=fixture", "-c", "user.email=fixture@localhost", "-c", "core.hooksPath=", "commit", "-qm", "implementation")
	commit := strings.TrimSpace(worktreeGit(t, r.Path, "rev-parse", "HEAD"))
	return ImplementationCommand{Worktree: r, Commit: commit, SourceAgentRun: "agent-run", Finalization: ImplementationFinalization{WorkUnit: "finalize", RunID: "finalize-run", Epoch: 1}}, port
}

func TestImplementationRejectsOmittedChanges(t *testing.T) {
	for _, kind := range []string{"unstaged", "staged", "untracked", "ignored", "assume-unchanged", "skip-worktree"} {
		t.Run(kind, func(t *testing.T) {
			c, port := implementationFixture(t)
			path := filepath.Join(c.Worktree.Path, "source.txt")
			switch kind {
			case "untracked":
				path = filepath.Join(c.Worktree.Path, "new.txt")
			case "ignored":
				worktreeGit(t, c.Worktree.Path, "-c", "core.excludesFile=", "config", "core.excludesFile", filepath.Join(c.Worktree.CommonDir, "test-ignore"))
				if err := os.WriteFile(filepath.Join(c.Worktree.CommonDir, "test-ignore"), []byte("ignored.txt\n"), 0600); err != nil {
					t.Fatal(err)
				}
				path = filepath.Join(c.Worktree.Path, "ignored.txt")
			case "assume-unchanged", "skip-worktree":
				worktreeGit(t, c.Worktree.Path, "update-index", "--"+kind, "source.txt")
			}
			if err := os.WriteFile(path, []byte("not captured"), 0600); err != nil {
				t.Fatal(err)
			}
			if kind == "staged" {
				worktreeGit(t, c.Worktree.Path, "add", "source.txt")
			}
			if _, err := CaptureImplementation(context.Background(), c, port); err == nil {
				t.Fatal("omitted changes accepted")
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != "not captured" {
				t.Fatal("workspace modified", err)
			}
		})
	}
}

func TestImplementationImmutableAndRetainedAfterGC(t *testing.T) {
	c, port := implementationFixture(t)
	ctx := context.Background()
	ref, err := CaptureImplementation(ctx, c, port)
	if err != nil {
		t.Fatal(err)
	}
	again, err := CaptureImplementation(ctx, c, port)
	if err != nil || ref != again {
		t.Fatal("capture not idempotent", err)
	}
	before, err := ReadImplementation(ctx, c.Worktree.GitRepository, ref)
	if err != nil {
		t.Fatal(err)
	}
	if before.Commit != c.Commit || before.Base != c.Worktree.BaseCommit || before.Provenance.RunID != c.Worktree.Origin.RunID || before.Provenance.WorktreeOwner != c.Worktree.Owner {
		t.Fatalf("wrong provenance: %+v", before)
	}
	raw, _ := json.Marshal(before)
	if sha256.Sum256(raw) != ref.Digest {
		t.Fatal("content digest mismatch")
	}
	// Only this disposable fixture is reset: remove normal branch/reflog reachability.
	worktreeGit(t, c.Worktree.Path, "reset", "--hard", c.Worktree.BaseCommit)
	worktreeGit(t, c.Worktree.GitRepository, "reflog", "expire", "--expire=now", "--all")
	worktreeGit(t, c.Worktree.GitRepository, "gc", "--prune=now")
	if err = os.WriteFile(filepath.Join(c.Worktree.Path, "source.txt"), []byte("later edit"), 0600); err != nil {
		t.Fatal(err)
	}
	// Fresh reads use only persisted Git objects/reference, not a Store or checkout.
	after, err := ReadImplementation(ctx, c.Worktree.GitRepository, ref)
	if err != nil || before != after {
		t.Fatal("immutable capture lost", err)
	}
	if got := worktreeGit(t, c.Worktree.GitRepository, "show", after.Commit+":source.txt"); got != "implementation" {
		t.Fatal("commit changed", got)
	}
	if got := worktreeGit(t, c.Worktree.GitRepository, "show", after.Base+":source.txt"); got != "base" {
		t.Fatal("base lost", got)
	}
}

func TestImplementationRequiresOwnedLeaseAndExactCommit(t *testing.T) {
	c, port := implementationFixture(t)
	ctx := context.Background()
	if _, err := CaptureImplementation(ctx, c, WorktreeLeasePort{}); err == nil {
		t.Fatal("missing lease accepted")
	}
	wrong := c
	wrong.Commit = "HEAD"
	if _, err := CaptureImplementation(ctx, wrong, port); err == nil {
		t.Fatal("symbolic commit accepted")
	}
	wrong = c
	wrong.Worktree.Origin.ClaimToken = "other"
	if _, err := CaptureImplementation(ctx, wrong, port); err == nil {
		t.Fatal("forged receipt accepted")
	}
	wrong = c
	wrong.Commit = c.Worktree.BaseCommit
	if _, err := CaptureImplementation(ctx, wrong, port); err == nil {
		t.Fatal("old commit accepted")
	}
	port.Validate = func(_ context.Context, origin WorktreeOrigin, path string) error {
		if origin != c.Worktree.Origin || path != c.Worktree.Path {
			t.Fatal("lease scope mismatch")
		}
		return ErrConflict
	}
	if _, err := CaptureImplementation(ctx, c, port); err == nil {
		t.Fatal("denied lease accepted")
	}
}
