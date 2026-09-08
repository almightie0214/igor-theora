package studio

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func reconciliationFixture(c PublishIntegrationCommand) ReconcileIntegrationCommand {
	a := c.Admission
	return ReconcileIntegrationCommand{Target: c.Target, Intent: IntegrationRefIntent{
		Identity: a.Intent, Reservation: a.Reservation, Origin: a.Origin,
		Target: a.Target, Ref: c.Target.Ref, Head: a.Head, Commit: a.Commit, Tree: a.Tree,
	}}
}

func TestReconcileIntegrationLostResult(t *testing.T) {
	for _, kind := range []string{"fast-forward", "diverged", "no-op"} {
		t.Run(kind, func(t *testing.T) {
			c := publishFixture(t, kind)
			// Discard all mutation output, as after response loss or a crash before
			// Flow's result commit. Only the durable intent survives recovery.
			if _, err := updateIntegrationRef(context.Background(), c); err != nil {
				t.Fatal(err)
			}
			q := reconciliationFixture(c)
			for range 2 {
				out, err := ReconcileIntegration(context.Background(), q)
				if err != nil || !out.RefConfirmed || out.Outcome != "ref_confirmed" || out.EffectState != "confirmed" || out.ObservedHead != q.Intent.Commit || out.Origin != q.Intent.Origin || out.Intent != q.Intent.Identity || out.Target != c.Target {
					t.Fatalf("%+v %v", out, err)
				}
			}
		})
	}
}

func TestReconcileIntegrationUnicodeWhitespaceRef(t *testing.T) {
	c := publishFixture(t, "diverged")
	for _, ref := range []string{"refs/heads/release\u00a02026", "refs/heads/release2026\u00a0"} {
		t.Run(ref, func(t *testing.T) {
			q := reconciliationFixture(c)
			q.Target.Ref, q.Intent.Ref = ref, ref
			worktreeGit(t, c.Target.Repository, "check-ref-format", ref)
			worktreeGit(t, c.Target.Repository, "update-ref", ref, c.Admission.Commit)
			out, err := ReconcileIntegration(context.Background(), q)
			if err != nil || !out.RefConfirmed || out.ObservedHead != c.Admission.Commit || out.Target.Ref != ref {
				t.Fatalf("%+v %v", out, err)
			}
		})
	}
}

func TestReconcileIntegrationCrashFenceIsPreserved(t *testing.T) {
	c := publishFixture(t, "diverged")
	if _, err := acquireIntegrationCheckoutFence(c); err != nil {
		t.Fatal(err)
	}
	// A crash can leave this fence after the ref update. Recovery reads evidence
	// without acquiring/removing the fence or granting another update.
	worktreeGit(t, c.Target.Repository, "update-ref", c.Target.Ref, c.Admission.Commit, c.Admission.Head)
	fence := filepath.Join(c.Target.Repository, "worktrees")
	before, err := os.ReadFile(fence)
	if err != nil {
		t.Fatal(err)
	}
	out, err := ReconcileIntegration(context.Background(), reconciliationFixture(c))
	if err != nil || !out.RefConfirmed {
		t.Fatalf("%+v %v", out, err)
	}
	after, err := os.ReadFile(fence)
	if err != nil || string(before) != string(after) {
		t.Fatal("reconciliation changed crash fence", err)
	}
}

func assertUnknownIntegration(t *testing.T, out IntegrationPublishEvidence, err error, intent string) {
	t.Helper()
	if err == nil || out.RefConfirmed || out.Outcome != "parked" || out.EffectState != "unknown" || out.Diagnostic == "" || out.Intent != intent {
		t.Fatalf("%+v %v", out, err)
	}
}

func TestReconcileIntegrationUnknownNeverReplays(t *testing.T) {
	for _, kind := range []string{"not-dispatched", "same-tree-descendant", "missing", "symbolic", "remote", "cancelled", "wrong-tree", "wrong-target", "wrong-ref"} {
		t.Run(kind, func(t *testing.T) {
			c := publishFixture(t, "diverged")
			q := reconciliationFixture(c)
			ctx := context.Background()
			switch kind {
			case "same-tree-descendant":
				next := strings.TrimSpace(worktreeGit(t, c.Target.Repository, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit-tree", c.Admission.Tree, "-p", c.Admission.Commit, "-m", "external writer"))
				worktreeGit(t, c.Target.Repository, "update-ref", c.Target.Ref, next)
			case "missing":
				worktreeGit(t, c.Target.Repository, "update-ref", "-d", c.Target.Ref)
			case "symbolic":
				worktreeGit(t, c.Target.Repository, "update-ref", "refs/heads/alias", c.Admission.Commit)
				worktreeGit(t, c.Target.Repository, "symbolic-ref", c.Target.Ref, "refs/heads/alias")
			case "remote":
				q.Target.Kind = "remote"
			case "cancelled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			case "wrong-tree":
				worktreeGit(t, c.Target.Repository, "update-ref", c.Target.Ref, c.Admission.Commit)
				q.Intent.Tree = c.Admission.Head
			case "wrong-target":
				q.Target.Key = "foreign"
			case "wrong-ref":
				q.Target.Ref = "refs/heads/foreign"
			}
			before := worktreeGit(t, c.Target.Repository, "for-each-ref")
			out, err := ReconcileIntegration(ctx, q)
			assertUnknownIntegration(t, out, err, q.Intent.Identity)
			if after := worktreeGit(t, c.Target.Repository, "for-each-ref"); after != before {
				t.Fatal("reconciliation mutated refs")
			}
		})
	}
}
