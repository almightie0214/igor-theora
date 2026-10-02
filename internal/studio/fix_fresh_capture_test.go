package studio

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestFreshFixCapturesAcceptedImplementationWithoutOriginalCheckout(t *testing.T) {
	for _, mode := range []string{"original_implementer_resume", "isolated_fixer"} {
		t.Run(mode, func(t *testing.T) {
			implementation, port := candidateImplementationFixture(t)
			repo := implementation.Worktree.GitRepository
			candidateWrite(t, repo, "source.txt", "target conflict")
			candidateCommit(t, repo)
			head := strings.TrimSpace(worktreeGit(t, repo, "rev-parse", "HEAD"))
			s, c, old, terminal := conflictGitAdmission(t, mode, implementation, []byte(`{"proposal":"accepted conflict repair"}`))
			prepareFreshFixFixture(t, s, &c.Fix, old, c.Fix.Request)
			q := c.Fix.Request
			origin := WorktreeOrigin{Project: q.Project, Goal: q.Goal, Task: q.Task, WorkUnit: q.WorkUnit, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}
			w, err := AllocateWorktree(t.Context(), WorktreeCommand{Origin: origin, GitRepository: repo, Root: candidateTempDir(t), BaseCommit: implementation.Commit}, port)
			if err != nil {
				t.Fatal(err)
			}
			c.Fix.Execution.Workspace, c.Workspace, c.Lease = w.Path, w, port
			// Preserve the private fixture checkout while making its old path absent.
			// Accepted Git objects and the current allocation remain independently valid.
			if err = os.Rename(implementation.Worktree.Path, implementation.Worktree.Path+".preserved"); err != nil {
				t.Fatal(err)
			}
			m, err := s.AdmitFix(t.Context(), c.Fix)
			if err != nil {
				t.Fatal(err)
			}
			r := beginConflictFixContinuation(t, s, m, terminal)
			completeConflictFixLoop(t, s, m, &r)
			fixed := resolveConflictCheckout(t, s, c, m, head, implementation.Commit)
			artifact, err := ReadImplementation(t.Context(), w.GitRepository, fixed)
			if err != nil || artifact.Provenance.WorktreeOwner != w.Owner || artifact.Provenance.RunID != q.RunID {
				t.Fatal("fresh capture lost exact current ownership", artifact, err)
			}
			assertConflictTerminal(t, s, old, terminal)
		})
	}
}

func TestFreshFixRejectsChangedAcceptedSourceOwner(t *testing.T) {
	implementation, port := candidateImplementationFixture(t)
	s, c, old, _ := conflictGitAdmission(t, "original_implementer_resume", implementation, []byte(`{"proposal":"accepted repair"}`))
	prepareFreshFixFixture(t, s, &c.Fix, old, c.Fix.Request)
	input := c.Fix.Request.Material.Inputs["implementation"]
	var ref ImplementationReference
	if err := json.Unmarshal(input.Payload, &ref); err != nil {
		t.Fatal(err)
	}
	artifact, err := ReadImplementation(t.Context(), implementation.Worktree.GitRepository, ref)
	if err != nil {
		t.Fatal(err)
	}
	artifact.Provenance.WorktreeOwner = "forged-source-owner"
	raw, _ := json.Marshal(artifact)
	changed := ref
	changed.Digest = sha256.Sum256(raw)
	if _, err = ReadImplementation(t.Context(), implementation.Worktree.GitRepository, changed); err == nil {
		t.Fatal("changed source owner authenticated under accepted object")
	}
	input.Payload, _ = json.Marshal(changed)
	input.Digest = sha256.Sum256(input.Payload)
	c.Fix.Request.Material.Inputs["implementation"] = input
	if _, err = s.AdmitFix(t.Context(), c.Fix); !errors.Is(err, ErrConflict) {
		t.Fatal("accepted assignment allowed source owner substitution", err)
	}
	forged := implementation
	forged.Worktree.Owner = artifact.Provenance.WorktreeOwner
	if _, err = CaptureImplementation(t.Context(), forged, port); !errors.Is(err, ErrConflict) {
		t.Fatal("capture minted forged source owner", err)
	}
}
