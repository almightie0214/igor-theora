package studio

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

// This composes deterministic executors and Flow owner readiness, not a model
// loop. The conflicting sibling keeps its private quarantine.
func TestIntegrationAcceptanceReviewedTreeAfterLostResult(t *testing.T) {
	requireStructuralGateCheckerExecution(t)
	ctx := context.Background()
	path := filepath.Join(candidateTempDir(t), "integration.db")
	db, s := openJournal(t, path)
	r := initializeDeveloperLoop(t, s)
	bundle := developerLoopBundle()
	bundle.Tasks[1].Workflow.Development.IntegrationGitTargetKey = "local-target"
	// D depends only on B; parked A must neither block B nor satisfy D.
	bundle.Edges = []flow.TaskEdge{{From: "B", To: "D", Kind: flow.RequiresSuccess}}
	if _, err := r.Publish(ctx, flow.PublishCommand{Project: "p", CommandID: "publish", Bundle: bundle}); err != nil {
		t.Fatal(err)
	}
	approveFlowFixture(t, r, "p")
	repo := candidateTempDir(t)
	worktreeGit(t, repo, "init", "-q")
	copyGateChecker(t, repo)
	candidateWrite(t, repo, "source.txt", "base\n")
	candidateCommit(t, repo)
	base := strings.TrimSpace(worktreeGit(t, repo, "rev-parse", "HEAD"))
	candidateWrite(t, repo, "source.txt", "B\n")
	worktreeGit(t, repo, "add", "-A")
	worktreeGit(t, repo, "-c", "user.name=fixture", "-c", "user.email=fixture@localhost", "commit", "-qm", "independent target head")
	head := strings.TrimSpace(worktreeGit(t, repo, "rev-parse", "HEAD"))
	seedDeveloperLoop(t, r, head)
	implementations := parallelDeveloperImplementations(t, r, repo, base)
	implementation, err := ReadImplementation(ctx, repo, implementations["B"])
	if err != nil {
		t.Fatal(err)
	}
	// Distinct messages keep same-parent/tree commits distinct even when their
	// author and committer timestamps fall in the same second.
	if worktreeGit(t, repo, "show", "-s", "--format=%B", head) == worktreeGit(t, repo, "show", "-s", "--format=%B", implementation.Commit) {
		t.Fatal("target and implementation commit identities depend on timestamps")
	}
	gate := prepareDeveloperLoop(t, r, repo, head, implementations, true)
	review := reviewDeveloperLoop(t, s, r, gate, manifestFixture(t, s), flow.DevelopmentReviewPassed)
	state, err := r.QueryRuntime(ctx, "p", "g")
	if err != nil || state.Tasks["A"] != flow.TaskParked || state.Tasks["B"] == flow.TaskSucceeded || state.Tasks["D"] != flow.TaskPending || review.receipt.Readiness == nil {
		t.Fatal("review readiness bypassed publication confirmation", state.Tasks, err)
	}
	admission := admitAcceptancePublish(t, r, repo, review)
	candidate, err := ReadCandidate(ctx, repo, gate.Candidate)
	if err != nil {
		t.Fatal(err)
	}
	target := candidate.IntegrationGitTarget
	if err = StageIntegrationCandidate(ctx, StageIntegrationCommand{SourceGitRepository: repo, IntegrationGitTarget: target, Candidate: gate.Candidate}); err != nil {
		t.Fatal(err)
	}
	publishAcceptanceIntent(t, repo, target, admission)
	// Git changed, but its response has not settled Flow. Reopen with only the
	// durable intent identity, never with a persisted mutation capability.
	assertAcceptancePending(t, r, "after-git")
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	_, s = openJournal(t, path)
	r = initializeDeveloperLoop(t, s)
	assertAcceptancePending(t, r, "after-crash")
	intent, err := r.QueryIntegrationIntent(ctx, "p", admission.Intent.Identity)
	if err != nil || intent.State != "unknown" {
		t.Fatal(intent, err)
	}
	confirmAcceptanceIntent(t, r, target, intent)
	assertAcceptanceNext(t, r)
}

func admitAcceptancePublish(t *testing.T, r flow.Root, repo string, review developerReview) flow.IntegrationAdmission {
	t.Helper()
	p := review.packet
	a, err := ReadCandidate(context.Background(), repo, p.Candidate)
	if err != nil {
		t.Fatal(err)
	}
	c := flow.AdmitIntegrationCommand{CommandID: "integration-intent", Candidate: flow.IntegrationCandidateEvidence{
		Binding:                 flow.ReviewBinding{Candidate: flow.ReviewCandidateReference(p.Candidate), Gate: flow.ReviewGateReference(p.Gate), Head: p.Head, Commit: p.Commit, Tree: p.Tree},
		IntegrationGitTargetKey: "local-target", IntegrationBranchRef: a.IntegrationBranchRef, ImplementationCommit: p.Implementation.Commit, PrepareRun: a.Preparation.RunID,
	}}
	if review.receipt.Readiness == nil || review.receipt.Readiness.Command.Candidate != c.Candidate {
		t.Fatal("publication differs from atomically settled review")
	}
	claim, err := r.Claim(context.Background(), flow.ClaimCommand{Project: "p", Goal: "g", CommandID: "publish-claim"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	c.Request = *claim.Request
	bad := c
	bad.Candidate.Binding.Tree = p.Head
	if _, err := r.AdmitIntegration(context.Background(), bad); err == nil {
		t.Fatal("unreviewed tree admitted")
	}
	admission, err := r.AdmitIntegration(context.Background(), c)
	if err != nil || !admission.MutationAllowed {
		t.Fatal(admission, err)
	}
	if replay, err := r.AdmitIntegration(context.Background(), c); err != nil || replay.MutationAllowed {
		t.Fatal("replay granted mutation", replay, err)
	}
	return admission
}

func publishAcceptanceIntent(t *testing.T, repo string, target IntegrationGitTarget, admission flow.IntegrationAdmission) {
	t.Helper()
	i := admission.Intent
	c := i.Candidate
	before := strings.TrimSpace(worktreeGit(t, target.GitRepository, "rev-parse", target.BranchRef))
	if before != c.Binding.Head || c.Binding.Commit == c.Binding.Head {
		t.Fatal("lost-result fixture requires an actual H-to-M ref change", before, c.Binding)
	}
	a := PublishIntegrationAdmission{MutationAllowed: admission.MutationAllowed, Intent: i.Identity, Reservation: i.Reservation, Origin: developerOrigin(i.Request), IntegrationGitTargetKey: c.IntegrationGitTargetKey,
		Candidate: CandidateReference(c.Binding.Candidate), Head: c.Binding.Head, Commit: c.Binding.Commit, Tree: c.Binding.Tree, ImplementationCommit: c.ImplementationCommit, PrepareRun: c.PrepareRun}
	out, err := PublishIntegration(context.Background(), PublishIntegrationCommand{SourceGitRepository: repo, IntegrationGitTarget: target, Admission: a})
	if err != nil || out.RefConfirmed || out.Outcome != "update_acknowledged" {
		t.Fatal(out, err)
	}
	commit := strings.TrimSpace(worktreeGit(t, target.GitRepository, "rev-parse", target.BranchRef))
	tree := strings.TrimSpace(worktreeGit(t, target.GitRepository, "rev-parse", target.BranchRef+"^{tree}"))
	if commit != c.Binding.Commit || tree != c.Binding.Tree {
		t.Fatal("prepared/gated/reviewed tree differs from actual publication", commit, tree, c.Binding)
	}
	worktreeGit(t, target.GitRepository, "merge-base", "--is-ancestor", c.Binding.Head, commit)
	t.Logf("exact publication C=%s H=%s M=%s tree=%s candidate=%x gate=%x intent=%s", c.ImplementationCommit, c.Binding.Head, commit, tree, c.Binding.Candidate.Digest, c.Binding.Gate.Digest, i.Identity)
}

func assertAcceptancePending(t *testing.T, r flow.Root, id string) {
	t.Helper()
	state, err := r.QueryRuntime(context.Background(), "p", "g")
	if err != nil || state.Tasks["A"] != flow.TaskParked || state.Tasks["B"] == flow.TaskSucceeded || state.Tasks["D"] != flow.TaskPending {
		t.Fatal("premature completion", state.Tasks, err)
	}
	claim, err := r.Claim(context.Background(), flow.ClaimCommand{Project: "p", Goal: "g", CommandID: id})
	if err != nil || claim.Request != nil {
		t.Fatal("claim before trusted ref confirmation", claim, err)
	}
}

func confirmAcceptanceIntent(t *testing.T, r flow.Root, target IntegrationGitTarget, i flow.IntegrationIntent) {
	t.Helper()
	c := i.Candidate
	q := ReconcileIntegrationCommand{IntegrationGitTarget: target, Intent: IntegrationRefIntent{Identity: i.Identity, Reservation: i.Reservation, Origin: developerOrigin(i.Request), IntegrationGitTargetKey: c.IntegrationGitTargetKey, IntegrationBranchRef: c.IntegrationBranchRef, Head: c.Binding.Head, Commit: c.Binding.Commit, Tree: c.Binding.Tree}}
	for _, id := range []string{"confirm", "confirm", "duplicate-confirm"} {
		out, err := ReconcileIntegration(context.Background(), q)
		if err != nil || !out.RefConfirmed || out.EffectState != "confirmed" || out.Outcome != "ref_confirmed" || out.Origin != q.Intent.Origin || out.ObservedHead != c.Binding.Commit || out.Tree != c.Binding.Tree {
			t.Fatal(out, err)
		}
		confirmation := flow.ConfirmIntegrationCommand{Project: i.Request.Project, CommandID: id, Evidence: flow.IntegrationConfirmationEvidence{Intent: out.Intent, Reservation: out.Reservation, RunID: out.Origin.RunID, Epoch: out.Origin.Epoch, ClaimToken: out.Origin.ClaimToken, Binding: c.Binding, IntegrationGitTargetKey: out.IntegrationGitTarget.RepositoryRefKey, IntegrationBranchRef: out.IntegrationGitTarget.BranchRef, ObservedHead: out.ObservedHead}}
		if _, err := r.ConfirmIntegration(context.Background(), confirmation); err != nil {
			t.Fatal(err)
		}
	}
}

func assertAcceptanceNext(t *testing.T, r flow.Root) {
	t.Helper()
	state, err := r.QueryRuntime(context.Background(), "p", "g")
	if err != nil || state.Tasks["A"] != flow.TaskParked || state.Tasks["B"] != flow.TaskSucceeded {
		t.Fatal(state.Tasks, err)
	}
	q := developerLoopClaim(t, r, "next")
	if q.Task != "D" {
		t.Fatal("wrong dependent", q)
	}
	claim, err := r.Claim(context.Background(), flow.ClaimCommand{Project: "p", Goal: "g", CommandID: "next-again"})
	if err != nil || claim.Request != nil {
		t.Fatal("duplicate next claim", claim, err)
	}
}
