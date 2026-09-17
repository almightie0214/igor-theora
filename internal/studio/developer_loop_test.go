package studio

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestDeveloperLoopReviewedPublicationReady(t *testing.T) {
	requireStructuralGateCheckerExecution(t)
	ctx := context.Background()
	path := filepath.Join(candidateTempDir(t), "loop.db")
	db, s := openJournal(t, path)
	r := initializeDeveloperLoop(t, s)
	bundle := developerLoopBundle()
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
	candidateCommit(t, repo)
	head := strings.TrimSpace(worktreeGit(t, repo, "rev-parse", "HEAD"))
	seedDeveloperLoop(t, r, head)
	implementations := parallelDeveloperImplementations(t, r, repo, base)
	// A conflicts with H; B is a clean no-content-delta merge. B must continue
	// through a real Fix/new candidate while A's conflict remains quarantined.
	gate := prepareDeveloperLoop(t, r, repo, head, implementations, true)
	admission := manifestFixture(t, s)
	first := reviewDeveloperLoop(t, s, r, gate, admission, flow.DevelopmentChangesRequested)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, s = openJournal(t, path)
	r = initializeDeveloperLoop(t, s)
	if replay, err := r.SettleDevelopment(ctx, first.result, first.application); err != nil || !reflect.DeepEqual(replay, first.receipt) {
		t.Fatal("changes_requested replay lost expansion", err)
	}
	settleDeveloperReviewTriage(t, r, string(first.packet.Implementation.Provenance.RunID))
	fixRoot := candidateTempDir(t)
	fix := developerResourceClaim(t, r, "fix", fixRoot)
	if fix.Task != "B" {
		t.Fatal("parked sibling claimed", fix)
	}
	fixed := captureDeveloperFix(t, r, repo, base, fixRoot, fix)
	gate = prepareDeveloperLoop(t, r, repo, head, map[flow.TaskID]ImplementationReference{"B": fixed}, false)
	last := reviewDeveloperLoop(t, s, r, gate, admission, flow.DevelopmentReviewPassed)
	if first.packet.Candidate == last.packet.Candidate || first.packet.Gate == last.packet.Gate || first.packet.Tree == last.packet.Tree || first.packet.Implementation.Commit == last.packet.Implementation.Commit {
		t.Fatal("Fix reused prior candidate/gate/implementation")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	_, s = openJournal(t, path)
	r = initializeDeveloperLoop(t, s)
	assertDeveloperPublicationReady(t, s, r, repo, head, last)
}

func settleDeveloperReviewTriage(t *testing.T, r flow.Root, implementationRun string) {
	t.Helper()
	triage := developerLoopClaim(t, r, "triage")
	assignment, err := r.PrepareReviewCorrections(t.Context(), triage, implementationRun, implementationRun)
	if err != nil {
		t.Fatal(err)
	}
	material, err := r.ReadClaimMaterial(t.Context(), triage)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.Settle(t.Context(), developerLoopResult(t, triage, "assigned", material.Node.Outputs[0], assignment)); err != nil {
		t.Fatal(err)
	}
}

func seedDeveloperLoop(t *testing.T, r flow.Root, head string) {
	t.Helper()
	claims := []flow.ExecutionRequest{developerLoopClaim(t, r, "seed-A"), developerLoopClaim(t, r, "seed-B")}
	for _, q := range claims {
		m, err := r.ReadClaimMaterial(context.Background(), q)
		if err != nil {
			t.Fatal(err)
		}
		c := developerLoopResult(t, q, "done", m.Node.Outputs[0], "specification")
		for _, p := range m.Node.Outputs[1:] {
			value := p.Name
			if p.Name == "target" {
				value = head
			}
			c.Outputs = append(c.Outputs, developerLoopResult(t, q, "done", p, value).Outputs[0])
		}
		if _, err = r.Settle(context.Background(), c); err != nil {
			t.Fatal(err)
		}
	}
}

type developerImplementation struct {
	request  flow.ExecutionRequest
	worktree WorktreeReceipt
}

func parallelDeveloperImplementations(t *testing.T, r flow.Root, repo, base string) map[flow.TaskID]ImplementationReference {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	roots, resources := map[flow.TaskID]string{}, map[flow.NodeID]flow.ExecutionResources{}
	for _, id := range []flow.TaskID{"A", "B"} {
		roots[id] = candidateTempDir(t)
		resources[flow.NodeID(string(id)+"-implement")] = flow.ExecutionResources{WritePaths: []string{roots[id]}}
	}
	entered := make(chan developerImplementation, 2)
	release := make(chan struct{})
	batch, err := r.DispatchReady(ctx, flow.DispatchCommand{Claim: flow.ClaimCommand{Project: "p", Goal: "g", CommandID: "implement-wave", Resources: resources, ReplayClass: flow.ReplaySideEffectFree}, Concurrency: 2}, func(ctx context.Context, q flow.ExecutionRequest) (flow.SettleReceipt, error) {
		w, err := AllocateWorktree(ctx, WorktreeCommand{Origin: developerOrigin(q), GitRepository: repo, Root: roots[q.Task], BaseCommit: base}, developerLease(r, q))
		if err != nil {
			return flow.SettleReceipt{}, err
		}
		if err = os.WriteFile(filepath.Join(w.Path, "source.txt"), []byte(string(q.Task)+"\n"), 0600); err != nil {
			return flow.SettleReceipt{}, err
		}
		entered <- developerImplementation{q, w}
		select {
		case <-release:
			return flow.SettleReceipt{}, nil
		case <-ctx.Done():
			return flow.SettleReceipt{}, ctx.Err()
		}
	})
	defer func() { batch.Cancel(); batch.Wait() }()
	if err != nil || len(batch.Runs) != 2 {
		t.Fatal("parallel admission", err)
	}
	var executions []developerImplementation
	for range 2 {
		select {
		case execution := <-entered:
			executions = append(executions, execution)
		case <-ctx.Done():
			t.Fatal("worktree writes did not overlap")
		}
	}
	// Keep both executor intervals open until capture and Flow settlement finish.
	refs := retainDeveloperImplementations(t, r, executions)
	close(release)
	batch.Wait()
	for _, run := range batch.Runs {
		if result := <-run.Done; result.Err != nil {
			t.Fatal(result.Err)
		}
	}
	return refs
}

func retainDeveloperImplementations(t *testing.T, r flow.Root, executions []developerImplementation) map[flow.TaskID]ImplementationReference {
	t.Helper()
	refs := map[flow.TaskID]ImplementationReference{}
	// This scenario observes A conflict before B enters the shared target queue.
	sort.Slice(executions, func(i, j int) bool { return executions[i].request.Task < executions[j].request.Task })
	for _, e := range executions {
		if got := strings.TrimSpace(string(mustDeveloperRead(t, filepath.Join(e.worktree.Path, "source.txt")))); got != string(e.request.Task) {
			t.Fatal("mixed workspace content", got)
		}
		candidateCommit(t, e.worktree.Path)
		ref := settleDeveloperFinalization(t, r, e.request, e.worktree, strings.TrimSpace(worktreeGit(t, e.worktree.Path, "rev-parse", "HEAD")))
		refs[e.request.Task] = ref
	}
	if len(refs) != 2 || refs["A"] == refs["B"] {
		t.Fatal("mixed implementation identity")
	}
	return refs
}

func settleDeveloperFinalization(t *testing.T, r flow.Root, source flow.ExecutionRequest, w WorktreeReceipt, commit string) ImplementationReference {
	t.Helper()
	developerLoopSettle(t, r, source, string(flow.DevelopmentSubmitted), map[string]string{"submission": "sealed"}, nil)
	work, err := r.QueryAdmissionWork(context.Background(), source.Project)
	if err != nil {
		t.Fatal(err)
	}
	var finalNode flow.NodeID
	resources := map[flow.NodeID]flow.ExecutionResources{}
	bundle, err := r.QueryBundle(t.Context(), source.Project, source.Goal, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range bundle.Tasks {
		for _, node := range task.Graph.Nodes {
			resources[node.ID] = source.Resources
		}
	}
	for _, item := range work {
		if item.Work.Stage == flow.DevelopmentFinalize {
			if item.Request.Task == source.Task {
				finalNode = item.Request.Node
			}
		}
	}
	if finalNode == "" {
		t.Fatal("finalizer not dependency-ready")
	}
	claim, err := r.Claim(context.Background(), flow.ClaimCommand{Project: source.Project, Goal: source.Goal, CommandID: "finalize-" + source.RunID, ReplayClass: flow.ReplaySideEffectFree, Resources: resources})
	if err != nil || claim.Request == nil || claim.Request.Node != finalNode {
		t.Fatal(claim, err)
	}
	q := *claim.Request
	lease := WorktreeLeasePort{Validate: func(ctx context.Context, origin WorktreeOrigin, path string) error {
		if origin != w.Origin || path != w.Path {
			return ErrConflict
		}
		return r.ValidateExecutionResources(ctx, q, flow.ExecutionResources{WritePaths: []string{path}})
	}}
	command := ImplementationCommand{Worktree: w, Commit: commit, SourceAgentRun: AgentRunID("agent-" + source.RunID), Finalization: ImplementationFinalization{Node: string(q.Node), RunID: q.RunID, Epoch: q.Epoch}}
	ref, err := CaptureImplementation(context.Background(), command, lease)
	if err != nil {
		t.Fatal(err)
	}
	developerLoopSettle(t, r, q, string(flow.DevelopmentFinalized), ref, nil)
	return ref
}

func developerOrigin(q flow.ExecutionRequest) WorktreeOrigin {
	return WorktreeOrigin{Project: string(q.Project), Goal: string(q.Goal), Task: string(q.Task), Node: string(q.Node), RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}
}

func developerLease(r flow.Root, q flow.ExecutionRequest) WorktreeLeasePort {
	return WorktreeLeasePort{Validate: func(ctx context.Context, origin WorktreeOrigin, path string) error {
		if origin != developerOrigin(q) {
			return ErrConflict
		}
		return r.ValidateExecutionResources(ctx, q, flow.ExecutionResources{WritePaths: []string{path}})
	}}
}

func mustDeveloperRead(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func assertDeveloperPublishFence(t *testing.T, r flow.Root) {
	t.Helper()
	ctx := context.Background()
	state, err := r.QueryRuntime(ctx, "p", "g")
	if err != nil || state.Tasks["A"] != flow.TaskParked || state.Tasks["B"] == flow.TaskSucceeded || state.Tasks["B"] == flow.TaskFailed || state.Tasks["D"] != flow.TaskPending {
		t.Fatal("premature completion", state.Tasks, err)
	}
	claim, err := r.Claim(ctx, flow.ClaimCommand{Project: "p", Goal: "g", CommandID: "after-reopen"})
	if err != nil || claim.Request == nil || claim.Request.Task != "B" || claim.Request.Integration == nil || !strings.HasSuffix(string(claim.Request.Node), string(flow.DevelopmentPublish)) {
		t.Fatal("reserved Publish did not become ready", claim, err)
	}
}

func assertDeveloperPublicationReady(t *testing.T, s *Store, r flow.Root, repo, head string, h developerReview) {
	t.Helper()
	ctx := context.Background()
	got, err := s.Manifest(ctx, h.manifest.Admission.Lane, h.manifest.ID)
	if err != nil || !reflect.DeepEqual(got.Admission.Review, h.packet) {
		t.Fatal("review packet lost on reopen", err)
	}
	replay, err := r.SettleDevelopment(ctx, h.result, h.application)
	if err != nil || !reflect.DeepEqual(replay, h.receipt) {
		t.Fatal("accepted verdict replay changed", err)
	}
	assertDeveloperPublishFence(t, r)
	if strings.TrimSpace(worktreeGit(t, repo, "rev-parse", "HEAD")) != head {
		t.Fatal("published ref moved")
	}
	a, err := ReadCandidate(ctx, repo, h.packet.Candidate)
	if err != nil || a.Head != head || a.Commit != h.packet.Commit || a.Tree != h.packet.Tree {
		t.Fatal("retained candidate identity", err)
	}
	var verdict flow.ReviewVerdict
	if err = json.Unmarshal(h.result.Outputs[0].Payload, &verdict); err != nil || verdict.Binding.Commit != a.Commit || verdict.Binding.Tree != a.Tree {
		t.Fatal("verdict identity", err)
	}
	t.Logf("reviewed-candidate C=%s H=%s M=%s tree=%s candidate=%x gate=%x verdict=%x", h.packet.Implementation.Commit, head, a.Commit, a.Tree, h.packet.Candidate.Digest, h.packet.Gate.Digest, h.result.Outputs[0].Digest)
}
