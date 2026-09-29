package studio

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestReconcileIntegrationClassifiesExactHeadWithoutMutation(t *testing.T) {
	for _, foreign := range []bool{false, true} {
		t.Run(map[bool]string{false: "expected-head", true: "foreign-same-tree"}[foreign], func(t *testing.T) {
			c := publishFixture(t, "diverged")
			want := "expected_head"
			if foreign {
				next := strings.TrimSpace(worktreeGit(t, c.IntegrationGitTarget.GitRepository, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit-tree", c.Admission.Tree, "-p", c.Admission.Commit, "-m", "external writer"))
				worktreeGit(t, c.IntegrationGitTarget.GitRepository, "update-ref", c.IntegrationGitTarget.BranchRef, next)
				want = "ref_conflict"
			}
			before := worktreeGit(t, c.IntegrationGitTarget.GitRepository, "for-each-ref")
			out, err := ReconcileIntegration(t.Context(), reconciliationFixture(c))
			if err != nil || out.Outcome != want || out.RefConfirmed || out.EffectState != "unknown" {
				t.Fatal(out, err)
			}
			if after := worktreeGit(t, c.IntegrationGitTarget.GitRepository, "for-each-ref"); before != after {
				t.Fatal("read-only reconciliation changed a ref")
			}
		})
	}
}

func TestRetryIntegrationRequiresCurrentAuthorityAndKeepsOriginalIntent(t *testing.T) {
	c := publishFixture(t, "diverged")
	c.Admission.MutationAllowed = false
	if out, err := RetryIntegration(t.Context(), c); err == nil || out.EffectState != "unknown" {
		t.Fatal("observation granted mutation", out, err)
	}
	checks := 0
	c.ValidateAuthority = func(context.Context) error { checks++; return nil }
	out, err := RetryIntegration(t.Context(), c)
	if err != nil || out.Outcome != "update_acknowledged" || out.Intent != c.Admission.Intent || out.EffectState != "unknown" || checks != 2 {
		t.Fatal(out, checks, err)
	}
	out, err = RetryIntegration(t.Context(), c)
	if err != nil || !out.RefConfirmed || checks != 2 {
		t.Fatal("already-published intent dispatched again", out, checks, err)
	}
}

func TestRetryIntegrationRejectsAuthorityRevocationAndExpectedOldRace(t *testing.T) {
	for _, race := range []string{"revoked", "foreign", "unavailable"} {
		t.Run(race, func(t *testing.T) {
			c := publishFixture(t, "diverged")
			checks := 0
			c.ValidateAuthority = func(context.Context) error {
				checks++
				if race == "foreign" {
					worktreeGit(t, c.IntegrationGitTarget.GitRepository, "update-ref", c.IntegrationGitTarget.BranchRef, c.Admission.ImplementationCommit)
				}
				if checks == 2 && race == "revoked" {
					return errors.New("authority revoked")
				}
				return nil
			}
			if race == "unavailable" {
				worktreeGit(t, c.IntegrationGitTarget.GitRepository, "update-ref", "-d", c.IntegrationGitTarget.BranchRef)
			}
			out, err := RetryIntegration(t.Context(), c)
			if err == nil || out.EffectState != "unknown" || out.RefConfirmed {
				t.Fatal(out, err)
			}
			if race == "unavailable" {
				if checks != 0 {
					t.Fatal("unavailable ref attempted authority/mutation", checks)
				}
				return
			}
			got := strings.TrimSpace(worktreeGit(t, c.IntegrationGitTarget.GitRepository, "rev-parse", c.IntegrationGitTarget.BranchRef))
			if got == c.Admission.Commit {
				t.Fatal("unsafe retry published")
			}
		})
	}
}
