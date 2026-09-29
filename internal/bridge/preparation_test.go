package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func preparationFixture(t *testing.T) (flow.ExecutionRequest, studio.CandidateCommand, studio.WorktreeLeasePort) {
	t.Helper()
	shortDir := func() string {
		p, err := os.MkdirTemp("", "p-")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := os.RemoveAll(p); err != nil {
				t.Error(err)
			}
		})
		return p
	}
	repo := shortDir()
	git := func(path string, args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", path, "-c", "core.hooksPath=", "-c", "user.name=test", "-c", "user.email=test@localhost"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git: %s: %v", out, err)
		}
		return strings.TrimSpace(string(out))
	}
	commit := func(path, content string) string {
		t.Helper()
		if err := os.WriteFile(filepath.Join(path, "source"), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		git(path, "add", "source")
		git(path, "commit", "-qm", "fixture")
		return git(path, "rev-parse", "HEAD")
	}
	git(repo, "init", "-q")
	base := commit(repo, "base")
	origin := studio.WorktreeOrigin{Project: "p", Goal: "g", Task: "t", WorkUnit: "implement", RunID: "implement-run", Epoch: 1, ClaimToken: "token"}
	port := studio.WorktreeLeasePort{Validate: func(context.Context, studio.WorktreeOrigin, string) error { return nil }}
	r, err := studio.AllocateWorktree(context.Background(), studio.WorktreeCommand{Origin: origin, GitRepository: repo, Root: shortDir(), BaseCommit: base}, port)
	if err != nil {
		t.Fatal(err)
	}
	c := commit(r.Path, "implementation")
	ref, err := studio.CaptureImplementation(context.Background(), studio.ImplementationCommand{Worktree: r, Commit: c, SourceAgentRun: "agent-run", Finalization: studio.ImplementationFinalization{WorkUnit: "finalize", RunID: "finalize-run", Epoch: 1}}, port)
	if err != nil {
		t.Fatal(err)
	}
	h := commit(repo, "target")
	origin.WorkUnit, origin.RunID = "prepare", "prepare-run"
	q := flow.ExecutionRequest{Project: "p", Goal: "g", Task: "t", WorkUnit: "prepare", RunID: "prepare-run", Epoch: 1, ClaimToken: "token", Inputs: map[string]flow.ArtifactBinding{"implementation": {ID: "source-C", Project: "p"}, "target": {ID: "source-H", Project: "p"}}}
	targetRepo := shortDir()
	git(targetRepo, "clone", "--bare", "--no-hardlinks", repo, ".")
	target, err := studio.PinIntegrationGitTarget(context.Background(), "local-target", targetRepo, git(repo, "symbolic-ref", "HEAD"))
	if err != nil {
		t.Fatal(err)
	}
	return q, studio.CandidateCommand{IntegrationGitTarget: target, Workspace: studio.WorktreeCommand{Origin: origin, GitRepository: repo, Root: shortDir(), BaseCommit: h}, IntegrationBranchRef: git(repo, "symbolic-ref", "HEAD"), Strategy: studio.CandidateStrategy, Implementation: ref}, port
}

func TestPrepareConflictArtifactSelectsFlowPark(t *testing.T) {
	q, c, port := preparationFixture(t)
	evidence, err := PrepareIntegrationEvidence(context.Background(), q, c, port)
	if err != nil || evidence.Conflict == nil {
		t.Fatal("conflict not returned to Flow", evidence, err)
	}
	assertPrepareConflictResult(t, q, c, evidence)
	_, err = PrepareIntegrationEvidence(context.Background(), q, c, port)
	if err == nil {
		t.Fatal("quarantined attempt replayed")
	}
}

func assertPrepareConflictResult(t *testing.T, q flow.ExecutionRequest, c studio.CandidateCommand, evidence flow.DevelopmentPrepareEvidence) {
	t.Helper()
	result, err := flow.CompleteDevelopmentPrepareResult(flow.SettleCommand{ReplayClass: flow.ReplaySideEffectFree}, q, evidence)
	if err != nil || result.Outcome != string(flow.DevelopmentConflict) {
		t.Fatal("Flow did not interpret conflict", result, err)
	}
	artifact := result.Outputs[0]
	var payload PreparationArtifact
	if err = json.Unmarshal(artifact.Payload, &payload); err != nil || payload.Candidate != nil || payload.Conflict == nil {
		t.Fatal("conflict submitted as candidate", err)
	}
	if strings.Contains(string(artifact.Payload), "token") || strings.Join(artifact.Sources, ",") != "source-C,source-H" {
		t.Fatal("invalid public lineage")
	}
	retained, err := studio.ReadPreparationFailureReference(context.Background(), c.Workspace.GitRepository, studio.PreparationFailureReference(*payload.Conflict))
	if err != nil {
		t.Fatal(err)
	}
	assertPreparationNotification(t, q, payload, retained)
	// This tests the semantic park only. Production effect reconciliation must
	// precede settlement; the bridge never fabricates this settled state.
	decision, err := flow.DecideDevelopmentResult(flow.DevelopmentPrepare, result)
	if err != nil || decision.TaskState != flow.TaskParked || decision.ParkReason != "integration_conflict" || decision.Next != "" {
		t.Fatal("conflict admitted successor", decision, err)
	}
}

func assertPreparationNotification(t *testing.T, q flow.ExecutionRequest, payload PreparationArtifact, retained studio.PreparationFailureEvidence) {
	t.Helper()
	e := payload.ConflictEvidence
	if e == nil || e.PreparationRun != q.RunID || e.Head != retained.Head || e.ImplementationCommit != retained.ImplementationCommit || e.Effect != retained.Effect || e.Strategy != retained.Strategy || len(e.MergeBases) != len(retained.MergeBases) || e.Reference.Object != payload.Conflict.Object || e.Reference.Digest != payload.Conflict.Digest {
		t.Fatal("notification evidence differs from retained Studio source", e)
	}
}

func TestPrepareOperationalErrorNeverBecomesConflict(t *testing.T) {
	q, c, port := preparationFixture(t)
	port.Validate = func(context.Context, studio.WorktreeOrigin, string) error { return errors.New("unknown effect lease") }
	evidence, err := PrepareIntegrationEvidence(context.Background(), q, c, port)
	if err == nil || evidence != (flow.DevelopmentPrepareEvidence{}) {
		t.Fatal("operational error emitted business outcome")
	}
	q.RunID = "foreign"
	if _, err = PrepareIntegrationEvidence(context.Background(), q, c, port); !errors.Is(err, studio.ErrConflict) {
		t.Fatal("foreign run accepted", err)
	}
}
