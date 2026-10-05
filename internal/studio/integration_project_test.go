package studio

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func projectPublishFixture(t *testing.T, kind string) PublishIntegrationCommand {
	t.Helper()
	c, port, implementation := candidateFixture(t, kind)
	if kind == "addition" {
		candidateWrite(t, implementation.Worktree.Path, "new.txt", "candidate addition")
		candidateCommit(t, implementation.Worktree.Path)
		implementation.Commit = strings.TrimSpace(worktreeGit(t, implementation.Worktree.Path, "rev-parse", "HEAD"))
		implementation.Finalization.RunID = "addition-finalization"
		var err error
		c.Implementation, err = CaptureImplementation(t.Context(), implementation, port)
		if err != nil {
			t.Fatal(err)
		}
	}
	target, err := PinIntegrationGitTarget(t.Context(), "local-target", c.Workspace.GitRepository, c.IntegrationBranchRef)
	if err != nil {
		t.Fatal(err)
	}
	c.IntegrationGitTarget = target
	ref, err := PrepareCandidate(t.Context(), c, port)
	if err != nil {
		t.Fatal(err)
	}
	a, err := ReadCandidate(t.Context(), c.Workspace.GitRepository, ref)
	if err != nil {
		t.Fatal(err)
	}
	return PublishIntegrationCommand{SourceGitRepository: c.Workspace.GitRepository, IntegrationGitTarget: target,
		Admission: PublishIntegrationAdmission{MutationAllowed: true, Intent: strings.Repeat("a", 64), Reservation: "reservation", Origin: WorktreeOrigin{Project: a.Preparation.Project, Goal: a.Preparation.Goal, Task: a.Preparation.Task, RunID: "publish-run", WorkUnit: "publish"}, IntegrationGitTargetKey: target.RepositoryRefKey, Candidate: ref, Head: a.Head, Commit: a.Commit, Tree: a.Tree, ImplementationCommit: implementation.Commit, PrepareRun: a.Preparation.RunID}}
}

func TestOriginalProjectExactPublication(t *testing.T) {
	for _, kind := range []string{"fast-forward", "diverged", "no-op"} {
		t.Run(kind, func(t *testing.T) {
			c := projectPublishFixture(t, kind)
			candidateWrite(t, c.SourceGitRepository, "user-untracked.txt", "preserved")
			out, err := ExecuteIntegration(t.Context(), c)
			if err != nil || out.Outcome != "update_acknowledged" || out.RefConfirmed {
				t.Fatal(out, err)
			}
			if got := strings.TrimSpace(worktreeGit(t, c.SourceGitRepository, "rev-parse", "HEAD")); got != c.Admission.Commit {
				t.Fatal(got)
			}
			if got := strings.TrimSpace(worktreeGit(t, c.SourceGitRepository, "status", "--porcelain", "--untracked-files=no")); got != "" {
				t.Fatal("stale checkout", got)
			}
			if got, _ := os.ReadFile(filepath.Join(c.SourceGitRepository, "user-untracked.txt")); string(got) != "preserved" {
				t.Fatal("untracked changed")
			}
			// Discard the response: recovery and duplicate requests use the original intent.
			for range 2 {
				evidence, err := RetryIntegration(t.Context(), c)
				if err != nil || !evidence.RefConfirmed || evidence.ObservedHead != c.Admission.Commit {
					t.Fatal(evidence, err)
				}
			}
		})
	}
}

func TestOriginalProjectProtectsUserState(t *testing.T) {
	for _, kind := range []string{"dirty", "staged", "assume-unchanged", "skip-worktree", "branch", "untracked", "ignored"} {
		t.Run(kind, func(t *testing.T) {
			c := projectPublishFixture(t, "fast-forward")
			repo := c.SourceGitRepository
			switch kind {
			case "dirty", "staged":
				candidateWrite(t, repo, "source.txt", "user change")
				if kind == "staged" {
					worktreeGit(t, repo, "add", "source.txt")
				}
			case "assume-unchanged", "skip-worktree":
				worktreeGit(t, repo, "update-index", "--"+kind, "source.txt")
				candidateWrite(t, repo, "source.txt", "user change")
			case "branch":
				worktreeGit(t, repo, "switch", "-c", "user-branch")
			case "untracked", "ignored":
				// Remove from the user's current index, keeping bytes: dirty state must refuse.
				worktreeGit(t, repo, "rm", "--cached", "source.txt")
				if kind == "ignored" {
					candidateWrite(t, repo, ".gitignore", "source.txt\n")
				}
			}
			before, _ := os.ReadFile(filepath.Join(repo, "source.txt"))
			out, err := ExecuteIntegration(t.Context(), c)
			if err == nil || out.RefConfirmed {
				t.Fatal("user state accepted", out, err)
			}
			after, _ := os.ReadFile(filepath.Join(repo, "source.txt"))
			if string(before) != string(after) || strings.TrimSpace(worktreeGit(t, repo, "rev-parse", c.IntegrationGitTarget.BranchRef)) != c.Admission.Head {
				t.Fatal("user work or branch overwritten")
			}
		})
	}
}

func TestOriginalProjectHeadChangeAndCancellation(t *testing.T) {
	t.Run("head changed", func(t *testing.T) {
		c := projectPublishFixture(t, "fast-forward")
		candidateWrite(t, c.SourceGitRepository, "later.txt", "new head")
		candidateCommit(t, c.SourceGitRepository)
		out, err := ExecuteIntegration(t.Context(), c)
		if err == nil || out.Outcome != "head_changed" || out.EffectState != "not_started" {
			t.Fatal(out, err)
		}
	})
	t.Run("cancel before checkout", func(t *testing.T) {
		c := projectPublishFixture(t, "fast-forward")
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		c.ValidateAuthority = func(context.Context) error { cancel(); return ctx.Err() }
		out, err := ExecuteIntegration(ctx, c)
		if err == nil || out.EffectState != "unknown" {
			t.Fatal(out, err)
		}
		evidence, err := ReconcileIntegration(t.Context(), reconciliationFixture(c))
		if err != nil || evidence.Outcome != "expected_head" {
			t.Fatal(evidence, err)
		}
		// Abrupt cancellation can retain Git's prepared lock files. Never steal
		// them or claim success; the owner must settle the unknown effect.
		if got := strings.TrimSpace(worktreeGit(t, c.SourceGitRepository, "status", "--porcelain", "--untracked-files=no")); got != "" {
			t.Fatal("cancellation changed checkout", got)
		}
	})
	t.Run("checkout switch fenced", func(t *testing.T) {
		c := projectPublishFixture(t, "fast-forward")
		c.ValidateAuthority = func(ctx context.Context) error {
			if _, err := worktreeCommand(ctx, c.SourceGitRepository, "symbolic-ref", "HEAD", "refs/heads/user"); err == nil {
				return errors.New("HEAD switch crossed lock")
			}
			return nil
		}
		if _, err := ExecuteIntegration(t.Context(), c); err != nil {
			t.Fatal(err)
		}
	})
}

func TestOriginalProjectConflictKeepsTarget(t *testing.T) {
	c, port, _ := candidateFixture(t, "conflict")
	target, err := PinIntegrationGitTarget(t.Context(), "local-target", c.Workspace.GitRepository, c.IntegrationBranchRef)
	if err != nil {
		t.Fatal(err)
	}
	c.IntegrationGitTarget = target
	ref, err := PrepareCandidate(t.Context(), c, port)
	var failure *PreparationFailure
	if ref != (CandidateReference{}) || !errors.As(err, &failure) || failure.Evidence.Kind != "integration_conflict" {
		t.Fatal("expected typed Maestro conflict evidence", ref, err)
	}
	if got := strings.TrimSpace(worktreeGit(t, c.Workspace.GitRepository, "rev-parse", "HEAD")); got != c.Workspace.BaseCommit {
		t.Fatal("conflict moved original", got)
	}
}

func TestOriginalProjectIndexFencesSwitch(t *testing.T) {
	c := projectPublishFixture(t, "fast-forward")
	repo := c.SourceGitRepository
	worktreeGit(t, repo, "branch", "other", c.Admission.Commit)
	release, err := prepareIntegrationProjectCheckout(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	before, err := os.ReadFile(filepath.Join(repo, "source.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = worktreeCommand(t.Context(), repo, "switch", "other"); err == nil {
		t.Fatal("switch crossed index lock")
	}
	after, _ := os.ReadFile(filepath.Join(repo, "source.txt"))
	if string(before) != string(after) {
		t.Fatal("failed switch changed checkout")
	}
	if got := strings.TrimSpace(worktreeGit(t, repo, "symbolic-ref", "HEAD")); got != c.IntegrationGitTarget.BranchRef {
		t.Fatal("switch moved HEAD", got)
	}
}

func TestOriginalProjectInterruptedCheckoutPreserved(t *testing.T) {
	c := projectPublishFixture(t, "fast-forward")
	release, err := prepareIntegrationProjectCheckout(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	if err = release(); err != nil {
		t.Fatal(err)
	}
	// Crash/cancel after checkout but before ref commit leaves H with partial effects.
	before, _ := os.ReadFile(filepath.Join(c.SourceGitRepository, "source.txt"))
	c.ValidateAuthority = func(context.Context) error { return nil }
	out, err := RetryIntegration(t.Context(), c)
	if err == nil || out.RefConfirmed || out.EffectState != "unknown" {
		t.Fatal(out, err)
	}
	after, _ := os.ReadFile(filepath.Join(c.SourceGitRepository, "source.txt"))
	if string(before) != string(after) || strings.TrimSpace(worktreeGit(t, c.SourceGitRepository, "rev-parse", "HEAD")) != c.Admission.Head {
		t.Fatal("partial checkout reset or succeeded")
	}
}

func TestOriginalProjectUntrackedObstruction(t *testing.T) {
	for _, ignored := range []bool{false, true} {
		t.Run(fmt.Sprint(ignored), func(t *testing.T) {
			c := projectPublishFixture(t, "addition")
			repo := c.SourceGitRepository
			if ignored {
				candidateWrite(t, repo, ".git/info/exclude", "new.txt\n")
			}
			candidateWrite(t, repo, "new.txt", "user untracked bytes")
			out, err := ExecuteIntegration(t.Context(), c)
			if err == nil || out.RefConfirmed {
				t.Fatal("obstruction accepted", out, err)
			}
			data, _ := os.ReadFile(filepath.Join(repo, "new.txt"))
			if string(data) != "user untracked bytes" || strings.TrimSpace(worktreeGit(t, repo, "rev-parse", "HEAD")) != c.Admission.Head {
				t.Fatal("obstruction lost")
			}
		})
	}
}

func TestOriginalProjectCaseFoldedObstruction(t *testing.T) {
	c := projectPublishFixture(t, "addition")
	repo := c.SourceGitRepository
	candidateWrite(t, repo, ".git/info/exclude", "NEW.txt\n")
	candidateWrite(t, repo, "NEW.txt", "user case alias")
	out, err := ExecuteIntegration(t.Context(), c)
	if err == nil || out.RefConfirmed {
		t.Fatal("case alias accepted", out, err)
	}
	data, _ := os.ReadFile(filepath.Join(repo, "NEW.txt"))
	if string(data) != "user case alias" || strings.TrimSpace(worktreeGit(t, repo, "rev-parse", "HEAD")) != c.Admission.Head {
		t.Fatal("case alias lost")
	}
}
