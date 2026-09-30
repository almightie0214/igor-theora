//go:build theora_fixture && windows

package bridge

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func currentPreservedWorkspaceFixture(t *testing.T) (*bridgeRuntime, flow.ExecutionRequest, studio.WorktreeReceipt, studio.WorktreeLeasePort, studio.PreservedSourceWorkspaceCommand) {
	t.Helper()
	rt, _, _ := activatedNativeSourceFixture(t)
	root := t.TempDir()
	repository := filepath.Join(root, "repository")
	if err := os.MkdirAll(repository, 0700); err != nil {
		t.Fatal(err)
	}
	developmentGit(t, repository, "init", "-q")
	allocationRoot := filepath.Join(root, "allocated")
	if err := os.MkdirAll(allocationRoot, 0700); err != nil {
		t.Fatal(err)
	}
	caller := flow.ExecutionControlCaller{Project: "p", Principal: "fixture", Operator: true, AuthorityRevision: "fixture"}
	preview, err := rt.root.flow.PreviewExecutionStart(t.Context(), caller, flow.ExecutionStartPreviewRequest{Target: flow.ExecutionTarget{Kind: flow.TargetProject, Project: "p"}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = rt.root.flow.StartExecution(t.Context(), caller, flow.StartExecutionCommand{Target: preview.Target, CommandID: "start-source-restore", Mode: preview.Mode, ExpectedHoldGeneration: preview.HoldGeneration, ExpectedScopeRevision: preview.ScopeRevision, ExpectedGraphs: preview.Graphs, PreviewDigest: preview.Digest, Reason: "explicit fresh current workspace"})
	if err != nil {
		t.Fatal(err)
	}
	claim, err := rt.root.flow.Claim(t.Context(), flow.ClaimCommand{Project: "p", Goal: "g", CommandID: "current-source-restore", Resources: map[flow.WorkID]flow.ExecutionResources{"blocked": {EffectKeys: []string{"native-original-effect"}}, "sibling": {WritePaths: []string{repository, allocationRoot}}}})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	q := *claim.Request
	origin := developmentOrigin(q)
	lease := rt.agents.developmentLease(q, origin)
	material, err := rt.root.flow.ReadClaimMaterial(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	request, err := studioClaimRequest(q, material)
	if err != nil {
		t.Fatal(err)
	}
	w, err := rt.root.studio.OpenImplementationWorkspace(t.Context(), studio.WorkWorkspaceCommand{Request: request, GitRepository: repository, WorktreeRoot: allocationRoot}, studio.IntegrationGitTarget{}, nil, func(ctx context.Context, paths []string) error {
		return rt.root.flow.ValidateExecutionResources(ctx, q, flow.ExecutionResources{WritePaths: paths})
	})
	if err != nil {
		t.Fatal(err)
	}
	if q.PreservedSource == nil {
		t.Fatal("authenticated source missing from immutable current claim")
	}
	command := studio.PreservedSourceWorkspaceCommand{Project: "p", Workflow: q.WorkflowRun, ContextKey: q.ContextKey, Command: "source-workspace-" + q.RunID, Binding: *preservedSourceStudioBinding(q.PreservedSource), Worktree: w}
	return rt, q, w, lease, command
}

func TestPreservedSourceFreshWorkspaceRestoresLatestCodeAndIndexUnderCurrentLease(t *testing.T) {
	rt, _, w, lease, command := currentPreservedWorkspaceFixture(t)
	_, err := rt.root.studio.PreparePreservedSourceWorkspace(t.Context(), command, lease)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"source.txt": "dirty\n", "untracked.txt": "untracked\n"} {
		raw, e := os.ReadFile(filepath.Join(w.Path, name))
		if e != nil || string(raw) != want {
			t.Fatal("original code not restored", name, string(raw), e)
		}
	}
	if got := developmentGit(t, w.Path, "show", ":source.txt"); got != "staged" {
		t.Fatal("original staged index not restored", got)
	}
	status, err := rt.root.flow.QueryPreservedSource(t.Context(), command.Binding.Source)
	if err != nil || len(status.HeldResources) != 1 {
		t.Fatal("owned restore released unrelated unknown original effect", err)
	}
}

func TestPreservedSourceRestoreReplayDoesNotOverwriteCurrentChanges(t *testing.T) {
	rt, _, w, lease, command := currentPreservedWorkspaceFixture(t)
	first, err := rt.root.studio.PreparePreservedSourceWorkspace(t.Context(), command, lease)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(w.Path, "source.txt"), []byte("later current work"), 0600); err != nil {
		t.Fatal(err)
	}
	called := 0
	unavailable := studio.WorktreeLeasePort{Validate: func(context.Context, studio.WorktreeOrigin, string) error { called++; return os.ErrNotExist }}
	replay, err := rt.root.studio.PreparePreservedSourceWorkspace(t.Context(), command, unavailable)
	if err != nil || called != 0 || replay.Digest != first.Digest {
		t.Fatal("restore replay required new authority", called, err)
	}
	raw, err := os.ReadFile(filepath.Join(w.Path, "source.txt"))
	if err != nil || string(raw) != "later current work" {
		t.Fatal("restore replay overwrote current work", err)
	}
}
