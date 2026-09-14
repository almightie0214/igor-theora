//go:build theora_fixture && windows

package bridge

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func workspaceRecoveryFixture(t *testing.T, before ...func(*bridgeRuntime, flow.ExecutionRequest)) (*developmentSession, AgentBinding, flow.ExecutionRequest, studio.WorktreeReceipt) {
	t.Helper()
	ctx := context.Background()
	rt, b := developmentRuntimeFixture(t)
	repo, base, target := developmentRepository(t)
	bundle := publishDevelopmentFixture(t, rt, target)
	b.Development = &DevelopmentBinding{GitRepository: repo, IntegrationGitTarget: target, WorktreeRoot: t.TempDir(), Stage: flow.DevelopmentImplement}
	b.Execution.Scratch = t.TempDir()
	c := DevelopmentTaskConfig{Goal: bundle.ID, Task: bundle.Tasks[0].ID, Stages: map[flow.DevelopmentStage]AgentBinding{flow.DevelopmentImplement: b}}
	s := &developmentSession{rt: rt, config: DevelopmentSessionConfig{Tasks: []DevelopmentTaskConfig{c}}}
	planned, err := planSessionTask(bundle.Project, c)
	if err != nil {
		t.Fatal(err)
	}
	b = planned.Stages[flow.DevelopmentImplement]
	resources := map[flow.NodeID]flow.ExecutionResources{"implement": sessionResources(b)}
	q := developmentClaim(t, rt, "incomplete-workspace", resources)
	for _, setup := range before {
		setup(rt, q)
	}
	if err = s.allocateTaskPaths(ctx, q, b); err != nil {
		t.Fatal(err)
	}
	lease := rt.agents.developmentLease(q, developmentOrigin(q))
	checks := 0
	port := studio.WorktreeLeasePort{Validate: func(ctx context.Context, o studio.WorktreeOrigin, path string) error {
		if err := lease.Validate(ctx, o, path); err != nil {
			return err
		}
		checks++
		if checks == 2 {
			if _, err := rt.root.flow.ReadWorkspaceRecoverySource(ctx, q.Project, q.RunID); err == nil {
				t.Fatal("live executor exposed recovery authority")
			}
			return errors.New("injected stop before allocation receipt")
		}
		return nil
	}}
	err = rt.agents.withDevelopmentEffect(ctx, q, repo, "workspace", func() (bool, error) {
		_, err := studio.AllocateWorktree(ctx, studio.WorktreeCommand{Origin: developmentOrigin(q), GitRepository: repo, Root: b.Development.WorktreeRoot, BaseCommit: base}, port)
		return false, err
	})
	if err == nil {
		t.Fatal("injection failed")
	}
	result := agentResultCommand(q)
	result.Class, result.EffectState = "effect_unknown", "unknown"
	if _, err = rt.root.flow.Settle(ctx, result); err != nil {
		t.Fatal(err)
	}
	intent, err := studio.ReadWorktreeIntent(ctx, repo, b.Development.WorktreeRoot, developmentOrigin(q))
	if err != nil {
		t.Fatal(err)
	}
	return s, b, q, intent
}

func TestDevelopmentWorkspaceRecoverySameTask(t *testing.T) {
	for _, state := range []string{"branch", "registered"} {
		t.Run(state, func(t *testing.T) {
			s, b, q, intent := workspaceRecoveryFixture(t)
			ctx := context.Background()
			before, err := s.rt.root.flow.QueryRunDetail(ctx, q.Project, q.Goal, q.RunID)
			if err != nil {
				t.Fatal(err)
			}
			if state == "branch" {
				developmentGit(t, intent.GitRepository, "worktree", "remove", "--force", "--force", intent.Path)
			} else {
				if err = os.WriteFile(filepath.Join(intent.Path, "retained.txt"), []byte("preserved\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			command := sessionWorkspaceRecoveryCommand{Project: q.Project, Run: q.RunID}
			path, err := s.recoverWorkspace(ctx, command)
			if err != nil || path != intent.Path {
				t.Fatal(path, err)
			}
			path, err = s.recoverWorkspace(ctx, command)
			if err != nil || path != intent.Path {
				t.Fatal("idempotent recovery", path, err)
			}
			after, err := s.rt.root.flow.QueryRunDetail(ctx, q.Project, q.Goal, q.RunID)
			before.Run.SlotState = ""
			if err != nil || !reflect.DeepEqual(before, after) {
				t.Fatal("original result changed", before, after, err)
			}
			assertRecoveredImplementation(t, s, b, q, intent)
			if state == "registered" {
				data, err := os.ReadFile(filepath.Join(intent.Path, "retained.txt"))
				if err != nil || string(data) != "preserved\n" {
					t.Fatal("original file lost", err)
				}
			}
			t.Log("original result retained; exact slot settled; same Task used original allocation through model, commit and implementation capture")
		})
	}
}

func assertRecoveredImplementation(t *testing.T, s *developmentSession, b AgentBinding, q flow.ExecutionRequest, intent studio.WorktreeReceipt) {
	t.Helper()
	next := developmentClaim(t, s.rt, "recovered-implement", map[flow.NodeID]flow.ExecutionResources{"implement": sessionResources(b)})
	if next.Task != q.Task || next.RunID == q.RunID || len(next.ReplacedRuns) != 1 || next.ReplacedRuns[0] != q.RunID {
		t.Fatal(next)
	}
	if result := executeDevelopmentFixture(t, s.rt, next, b); len(result.Artifacts) != 1 {
		t.Fatal(result)
	}
	manifest, err := s.rt.agents.store.NodeRunManifest(context.Background(), string(q.Project), next.RunID)
	if err != nil || manifest.Admission.Execution.Workspace != intent.Path {
		t.Fatal("workspace changed", manifest, err)
	}
}

func TestDevelopmentWorkspaceRecoveryRejectsOtherEffectsAndScope(t *testing.T) {
	s, b, q, intent := workspaceRecoveryFixture(t)
	ctx := context.Background()
	source, err := s.rt.root.flow.ReadWorkspaceRecoverySource(ctx, q.Project, q.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.rt.root.flow.ValidateWorkspaceRecovery(ctx, source, filepath.Join(t.TempDir(), "other", "source")); err == nil {
		t.Fatal("foreign path authorized")
	}
	bad := source
	bad.Request.ClaimToken = "other"
	if err = s.rt.root.flow.ValidateWorkspaceRecovery(ctx, bad, intent.Path); err == nil {
		t.Fatal("foreign claim authorized")
	}
	s.config.Tasks[0].Stages[flow.DevelopmentImplement].Development.GitRepository = t.TempDir()
	if _, err = s.recoverWorkspace(ctx, sessionWorkspaceRecoveryCommand{Project: q.Project, Run: q.RunID}); err == nil {
		t.Fatal("changed repository recovered")
	}
	b.Development.GitRepository = intent.GitRepository
	state, err := s.rt.root.flow.QueryRunDetail(ctx, q.Project, q.Goal, q.RunID)
	if err != nil || state.Run.SlotState != "quarantined" {
		t.Fatal(state, err)
	}
}
