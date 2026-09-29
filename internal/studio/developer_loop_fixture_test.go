package studio

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func seedDeveloperLoop(t *testing.T, r flow.Root, head string) {
	t.Helper()
	claims := []flow.ExecutionRequest{developerLoopClaim(t, r, "seed-A"), developerLoopClaim(t, r, "seed-B")}
	for _, q := range claims {
		m, err := r.ReadClaimMaterial(context.Background(), q)
		if err != nil {
			t.Fatal(err)
		}
		c := developerLoopResult(t, q, "done", m.WorkUnit.Outputs[0], "specification")
		for _, p := range m.WorkUnit.Outputs[1:] {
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
	roots, resources := map[flow.TaskID]string{}, map[flow.WorkID]flow.ExecutionResources{}
	for _, id := range []flow.TaskID{"A", "B"} {
		roots[id] = candidateTempDir(t)
		resources[flow.WorkID(string(id)+"-implement")] = flow.ExecutionResources{WritePaths: []string{roots[id]}}
	}
	requests := make([]flow.ExecutionRequest, 0, len(roots))
	for _, id := range []flow.TaskID{"A", "B"} {
		claim, err := r.Claim(ctx, flow.ClaimCommand{Project: "p", Goal: "g", CommandID: "implement-" + string(id), Resources: resources, ReplayClass: flow.ReplaySideEffectFree})
		if err != nil || claim.Request == nil {
			t.Fatal("parallel admission", id, claim, err)
		}
		requests = append(requests, *claim.Request)
	}
	entered := make(chan developerImplementation, len(requests))
	release := make(chan struct{})
	errors := make(chan error, len(requests))
	var active sync.WaitGroup
	for _, request := range requests {
		q := request
		active.Go(func() {
			w, err := AllocateWorktree(ctx, WorktreeCommand{Origin: developerOrigin(q), GitRepository: repo, Root: roots[q.Task], BaseCommit: base}, developerLease(r, q))
			if err == nil {
				err = os.WriteFile(filepath.Join(w.Path, "source.txt"), []byte(string(q.Task)+"\n"), 0o600)
			}
			if err != nil {
				errors <- err
				return
			}
			entered <- developerImplementation{q, w}
			select {
			case <-release:
			case <-ctx.Done():
			}
		})
	}
	var executions []developerImplementation
	for range requests {
		select {
		case execution := <-entered:
			executions = append(executions, execution)
		case err := <-errors:
			t.Fatal(err)
		case <-ctx.Done():
			t.Fatal("worktree writes did not overlap")
		}
	}
	refs := retainDeveloperImplementations(t, r, executions)
	close(release)
	active.Wait()
	select {
	case err := <-errors:
		t.Fatal(err)
	default:
	}
	return refs
}

func retainDeveloperImplementations(t *testing.T, r flow.Root, executions []developerImplementation) map[flow.TaskID]ImplementationReference {
	t.Helper()
	refs := map[flow.TaskID]ImplementationReference{}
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
	var finalNode flow.WorkID
	resources := map[flow.WorkID]flow.ExecutionResources{}
	bundle, err := r.QueryBundle(t.Context(), source.Project, source.Goal, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range bundle.Tasks {
		for _, node := range task.Workflow.Units {
			resources[node.ID] = source.Resources
		}
	}
	for _, item := range work {
		if item.Work.Stage == flow.DevelopmentFinalize && item.Request.Task == source.Task {
			finalNode = item.Request.WorkUnit
		}
	}
	if finalNode == "" {
		t.Fatal("finalizer not dependency-ready")
	}
	claim, err := r.Claim(context.Background(), flow.ClaimCommand{Project: source.Project, Goal: source.Goal, CommandID: "finalize-" + source.RunID, ReplayClass: flow.ReplaySideEffectFree, Resources: resources})
	if err != nil || claim.Request == nil || claim.Request.WorkUnit != finalNode {
		t.Fatal(claim, err)
	}
	q := *claim.Request
	lease := WorktreeLeasePort{Validate: func(ctx context.Context, origin WorktreeOrigin, path string) error {
		if origin != w.Origin || path != w.Path {
			return ErrConflict
		}
		return r.ValidateExecutionResources(ctx, q, flow.ExecutionResources{WritePaths: []string{path}})
	}}
	command := ImplementationCommand{Worktree: w, Commit: commit, SourceAgentRun: AgentRunID("agent-" + source.RunID), Finalization: ImplementationFinalization{WorkUnit: string(q.WorkUnit), RunID: q.RunID, Epoch: q.Epoch}}
	ref, err := CaptureImplementation(context.Background(), command, lease)
	if err != nil {
		t.Fatal(err)
	}
	developerLoopSettle(t, r, q, string(flow.DevelopmentFinalized), ref, nil)
	return ref
}

func developerOrigin(q flow.ExecutionRequest) WorktreeOrigin {
	return WorktreeOrigin{Project: string(q.Project), Goal: string(q.Goal), Task: string(q.Task), WorkUnit: string(q.WorkUnit), RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}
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
