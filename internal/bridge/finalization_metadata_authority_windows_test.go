//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestFinalizationMetadataAuthorityActualFinalizer(t *testing.T) {
	f := newFinalizationMetadataFixture(t)
	ctx := t.Context()
	lock := filepath.Join(f.workspace.GitDir, "index.lock")
	lease := f.rt.agents.finalizationLease(f.request, f.material, f.binding, f.workspace)
	if err := lease.Validate(ctx, f.workspace.Origin, lock); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("dormant repository key authorized metadata before finalization started", err)
	}
	var invocations int
	if err := f.rt.database.QueryRow(`SELECT count(*) FROM studio_http_intents`).Scan(&invocations); err != nil {
		t.Fatal(err)
	}

	// This calls the actual finalizer, including its own active operation, current
	// Crew validation, native commit/capture and Flow acceptance. No lease is stubbed.
	result := executeDevelopmentFixture(t, f.rt, f.request, f.binding)
	receipt := assertFinalizationMetadataResult(t, f, result)
	commit := assertFinalizationMetadataCapture(t, f, receipt.Reference)
	assertFinalizationMetadataLockRemoved(t, f, lock)
	var after int
	if err := f.rt.database.QueryRow(`SELECT count(*) FROM studio_http_intents`).Scan(&after); err != nil || after != invocations {
		t.Fatal("metadata finalization repeated the source model", invocations, after, err)
	}
	if err := lease.Validate(ctx, f.workspace.Origin, lock); err == nil {
		t.Fatal("completed finalizer claim retained metadata mutation authority")
	}
	t.Logf("actual finalizer run=%s epoch=%d commit=%s: original active operation, current Crew, matching lock creation/removal proof, one Artifact; model invocations=%d unchanged", f.request.RunID, f.request.Epoch, commit, after)
}

func assertFinalizationMetadataResult(t *testing.T, f finalizationMetadataFixture, result flow.SettleReceipt) studio.ImplementationFinalizationReceipt {
	t.Helper()
	ctx := t.Context()
	if len(result.Artifacts) != 1 || result.Artifacts["implementation"].ProducerRun != f.request.RunID {
		t.Fatal("finalizer did not accept exactly one implementation", result)
	}
	source, err := f.rt.root.flow.ReadExecutionOperationSource(ctx, f.request.Project, f.request.RunID, "finalize")
	if err != nil || source.Operation.State != "settled" || source.Operation.Key != f.workspace.GitRepository || !reflect.DeepEqual(source.Request, f.request) {
		t.Fatal("actual finalizer did not retain its exact operation claim", source, err)
	}
	finalization := studio.ImplementationFinalization{WorkUnit: string(f.request.WorkUnit), RunID: f.request.RunID, Epoch: f.request.Epoch}
	receipt, found, err := f.rt.agents.store.ReplayImplementationFinalization(ctx, f.submission, finalization)
	if err != nil || !found {
		t.Fatal("actual finalizer receipt missing", found, err)
	}
	return receipt
}

func assertFinalizationMetadataCapture(t *testing.T, f finalizationMetadataFixture, ref studio.ImplementationReference) string {
	t.Helper()
	ctx := t.Context()
	commit, err := studio.ObserveImplementationCommit(ctx, f.workspace, f.submission)
	if err != nil || !commit.EffectsSettled || commit.Commit == "" || commit.Commit == f.submission.SourceHead {
		t.Fatal("actual finalizer did not complete its native commit", commit, err)
	}
	finalization := studio.ImplementationFinalization{WorkUnit: string(f.request.WorkUnit), RunID: f.request.RunID, Epoch: f.request.Epoch}
	capture := studio.ImplementationCommand{Worktree: f.workspace, Commit: commit.Commit, SourceAgentRun: f.submission.AgentRun, Finalization: finalization}
	observed, err := studio.ObserveImplementationCapture(ctx, capture)
	if err != nil || !observed.EffectsSettled || observed.Reference != ref {
		t.Fatal("actual finalizer did not complete capture and metadata cleanup", observed, err)
	}
	return commit.Commit
}

func assertFinalizationMetadataLockRemoved(t *testing.T, f finalizationMetadataFixture, lock string) {
	t.Helper()
	slot := filepath.Join(filepath.Dir(f.workspace.Path), fmt.Sprintf("implementation-capture-%x", sha256.Sum256([]byte(f.request.RunID))))
	proof, err := os.ReadFile(filepath.Join(slot, "index-lock.json"))
	if err != nil || len(proof) == 0 {
		t.Fatal("actual capture did not record its managed metadata lock", err)
	}
	removed, err := os.ReadFile(filepath.Join(slot, "index-lock-removed.json"))
	if err != nil || !bytes.Equal(proof, removed) {
		t.Fatal("capture did not remove the same proven metadata lock", err)
	}
	if _, err := os.Lstat(lock); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("completed finalizer retained index.lock", err)
	}
}

func TestFinalizationMetadataAuthorityRevalidation(t *testing.T) {
	f := newFinalizationMetadataFixture(t)
	w, q := f.workspace, f.request
	lease := f.rt.agents.finalizationLease(q, f.material, f.binding, w)
	before := finalizationMetadataFiles(t, w)
	status := developmentGit(t, w.Path, "--no-optional-locks", "status", "--porcelain=v1", "--untracked-files=all")
	if status == "" {
		t.Fatal("source submission must retain actual uncommitted model work")
	}
	testFinalizationMetadataOperations(t, f, lease)
	testFinalizationMetadataAllocations(t, f, lease, before)
	testFinalizationMetadataCurrentAuthority(t, f, lease)
	testFinalizationMetadataRetiredAuthority(t, f, lease)
	assertFinalizationMetadataUnchanged(t, f, before, status)
	t.Log("dormant/wrong operation, foreign metadata/origin/allocation, changed receipt, stale token/epoch, revoked current Crew and reopened owner rejected; exact active path allowed; original source/index/HEAD/receipt and unknown hold preserved")
}

func testFinalizationMetadataOperations(t *testing.T, f finalizationMetadataFixture, lease studio.WorktreeLeasePort) {
	t.Helper()
	ctx := t.Context()
	w, q := f.workspace, f.request
	lock := filepath.Join(w.GitDir, "index.lock")
	t.Run("dormant_repository_key", func(t *testing.T) {
		if err := f.rt.root.flow.ValidateExecutionResources(ctx, q, flow.ExecutionResources{OperationKeys: []string{w.GitRepository}}); err != nil {
			t.Fatal("fixture lacks dormant repository authority", err)
		}
		if err := lease.Validate(ctx, w.Origin, lock); !errors.Is(err, sql.ErrNoRows) {
			t.Fatal("repository key without active finalize operation authorized metadata", err)
		}
	})
	t.Run("different_active_operation", func(t *testing.T) {
		acquired, err := f.rt.root.flow.ReserveExecutionOperation(ctx, q, "metadata-probe", w.GitRepository)
		if err != nil || !acquired {
			t.Fatal("reserving unrelated operation", acquired, err)
		}
		if err := lease.Validate(ctx, w.Origin, lock); !errors.Is(err, sql.ErrNoRows) {
			t.Fatal("unrelated active operation authorized finalizer metadata", err)
		}
		// The probe performed no physical effect; settle its original reservation.
		if err := f.rt.root.flow.SettleExecutionOperation(ctx, q, "metadata-probe", true); err != nil {
			t.Fatal(err)
		}
	})
	acquired, err := f.rt.root.flow.ReserveExecutionOperation(ctx, q, "finalize", w.GitRepository)
	if err != nil || !acquired {
		t.Fatal("reserving original finalizer operation", acquired, err)
	}
	t.Run("exact_metadata_and_normal_workspace", func(t *testing.T) {
		if err := f.rt.root.flow.ValidateExecutionResources(ctx, q, flow.ExecutionResources{WritePaths: []string{lock}}); err == nil {
			t.Fatal("fixture accidentally includes Git metadata in normal writable paths")
		}
		for _, path := range []string{lock, w.Path, filepath.Join(w.Path, "source.txt")} {
			if err := lease.Validate(ctx, w.Origin, path); err != nil {
				t.Fatalf("current finalizer rejected authorized path %q: %v", path, err)
			}
		}
	})
}

func testFinalizationMetadataAllocations(t *testing.T, f finalizationMetadataFixture, lease studio.WorktreeLeasePort, before map[string][]byte) {
	t.Helper()
	ctx := t.Context()
	w, q := f.workspace, f.request
	lock := filepath.Join(w.GitDir, "index.lock")
	t.Run("foreign_metadata_and_repository_paths", func(t *testing.T) {
		for _, path := range []string{
			w.GitDir,
			filepath.Join(w.GitDir, "index"),
			filepath.Join(w.GitDir, "HEAD.lock"),
			filepath.Join(w.CommonDir, "index.lock"),
			filepath.Join(w.GitDir, "index.lock", "child"),
			filepath.Join(w.GitRepository, "source.txt"),
		} {
			if err := lease.Validate(ctx, w.Origin, path); err == nil {
				t.Errorf("active repository operation authorized foreign path %q", path)
			}
		}
	})
	t.Run("foreign_origin_and_allocation", func(t *testing.T) {
		foreign := w.Origin
		foreign.RunID += "-foreign"
		if err := lease.Validate(ctx, foreign, lock); !errors.Is(err, studio.ErrConflict) {
			t.Fatal("foreign writer inherited finalizer metadata authority", err)
		}
		changed := w
		changed.GitDir = w.CommonDir
		other := f.rt.agents.finalizationLease(q, f.material, f.binding, changed)
		if err := other.Validate(ctx, changed.Origin, filepath.Join(changed.GitDir, "index.lock")); err == nil {
			t.Fatal("substituted allocation authorized repository index.lock")
		}
	})
	t.Run("allocation_changed_after_lease_creation", func(t *testing.T) {
		path := filepath.Join(filepath.Dir(w.Path), "receipt.json")
		original := before[path]
		changed := w
		changed.Owner += "-changed"
		raw, err := json.Marshal(changed)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := os.WriteFile(path, original, 0600); err != nil {
				t.Error("restore original fixture receipt", err)
			}
		})
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		if err := lease.Validate(ctx, w.Origin, lock); err == nil {
			t.Fatal("cached lease ignored changed allocation evidence")
		}
	})
}

func testFinalizationMetadataCurrentAuthority(t *testing.T, f finalizationMetadataFixture, lease studio.WorktreeLeasePort) {
	t.Helper()
	ctx := t.Context()
	w, q := f.workspace, f.request
	lock := filepath.Join(w.GitDir, "index.lock")
	t.Run("stale_token_and_epoch", func(t *testing.T) {
		for _, stale := range []flow.ExecutionRequest{
			func() flow.ExecutionRequest { v := q; v.ClaimToken += "-stale"; return v }(),
			func() flow.ExecutionRequest { v := q; v.Epoch++; return v }(),
		} {
			port := f.rt.agents.finalizationLease(stale, f.material, f.binding, w)
			if err := port.Validate(ctx, w.Origin, lock); !errors.Is(err, flow.ErrStaleRun) {
				t.Fatal("stale finalizer claim authorized metadata", err)
			}
		}
	})
	t.Run("current_crew_revokes_cached_lease", func(t *testing.T) {
		publishFinalizationMetadataCrew(t, f, true)
		if err := lease.Validate(ctx, w.Origin, lock); !errors.Is(err, studio.ErrProcessAuthority) {
			t.Fatal("historical Crew binding bypassed current workspace.write denial", err)
		}
		publishFinalizationMetadataCrew(t, f, false)
		if err := lease.Validate(ctx, w.Origin, lock); err != nil {
			t.Fatal("current Crew grant did not restore the same live finalizer authority", err)
		}
	})
}

func testFinalizationMetadataRetiredAuthority(t *testing.T, f finalizationMetadataFixture, lease studio.WorktreeLeasePort) {
	t.Helper()
	ctx := t.Context()
	w, q := f.workspace, f.request
	lock := filepath.Join(w.GitDir, "index.lock")
	t.Run("unknown_operation_is_not_active", func(t *testing.T) {
		if err := f.rt.root.flow.SettleExecutionOperation(ctx, q, "finalize", false); err != nil {
			t.Fatal(err)
		}
		if err := lease.Validate(ctx, w.Origin, lock); !errors.Is(err, flow.ErrOperationProtected) {
			t.Fatal("unknown finalizer operation granted new metadata mutation", err)
		}
	})
	t.Run("old_claim_after_owner_reopen", func(t *testing.T) {
		reopenDevelopmentFlow(t, f.rt)
		port := f.rt.agents.finalizationLease(q, f.material, f.binding, w)
		if err := port.Validate(ctx, w.Origin, lock); !errors.Is(err, flow.ErrStaleRun) {
			t.Fatal("old finalizer claim authorized metadata after Flow reopen", err)
		}
		source, err := f.rt.root.flow.ReadExecutionOperationSource(ctx, q.Project, q.RunID, "finalize")
		if err != nil || source.Operation.State != "unknown" || !reflect.DeepEqual(source.Request, q) {
			t.Fatal("rejected stale mutation changed original protected operation", source, err)
		}
	})
}

func assertFinalizationMetadataUnchanged(t *testing.T, f finalizationMetadataFixture, before map[string][]byte, status string) {
	t.Helper()
	w, q := f.workspace, f.request
	lock := filepath.Join(w.GitDir, "index.lock")
	if !reflect.DeepEqual(finalizationMetadataFiles(t, w), before) || developmentGit(t, w.Path, "--no-optional-locks", "status", "--porcelain=v1", "--untracked-files=all") != status {
		t.Fatal("authority checks changed source bytes, index, HEAD or allocation receipt")
	}
	if _, err := os.Lstat(lock); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("authority observation created or adopted index.lock", err)
	}
	var finalizations, artifacts int
	err := f.rt.database.QueryRow(`SELECT
		(SELECT count(*) FROM studio_implementation_finalizations WHERE finalization_run=?),
		(SELECT count(*) FROM flow_artifacts WHERE producer_run_id=?)`, q.RunID, q.RunID).Scan(&finalizations, &artifacts)
	if err != nil || finalizations != 0 || artifacts != 0 {
		t.Fatal("authority observation claimed finalization success", finalizations, artifacts, err)
	}
}

type finalizationMetadataFixture struct {
	rt         *bridgeRuntime
	binding    AgentBinding
	request    flow.ExecutionRequest
	material   flow.ClaimMaterial
	submission studio.ImplementationSubmission
	workspace  studio.WorktreeReceipt
}

func newFinalizationMetadataFixture(t *testing.T) finalizationMetadataFixture {
	t.Helper()
	rt, binding := developmentRuntimeFixture(t)
	repo, _, target := developmentRepository(t)
	root := t.TempDir()
	bundle := publishDevelopmentFixture(t, rt, target)
	binding.Development = &DevelopmentBinding{GitRepository: repo, IntegrationGitTarget: target, WorktreeRoot: root, Stage: flow.DevelopmentImplement}
	source := developmentClaim(t, rt, "metadata-source", developmentResources(bundle, root, repo, target.RepositoryRefKey))
	if result := executeDevelopmentFixture(t, rt, source, binding); result.Artifacts["submission"].ProducerRun != source.RunID {
		t.Fatal("actual source implementation did not produce its submission", result)
	}
	binding.Development.Stage = flow.DevelopmentFinalize
	q := developmentClaim(t, rt, "metadata-finalizer", developmentResources(currentDevelopmentBundle(t, rt), root, repo, target.RepositoryRefKey))
	material, err := rt.agents.developmentMaterial(t.Context(), q, binding)
	if err != nil {
		t.Fatal(err)
	}
	var submission studio.ImplementationSubmission
	if err := developmentInput(material, "submission", &submission); err != nil {
		t.Fatal(err)
	}
	if q.Handoff == nil || q.Handoff.SourceRun != source.RunID || q.Handoff.SubmissionDigest != material.Inputs["submission"].Digest || q.RunID == source.RunID {
		t.Fatal("fixture did not claim the actual finalizer's source handoff", q)
	}
	w, err := rt.agents.finalizationWorkspace(t.Context(), submission, repo)
	if err != nil || w.Origin.RunID != source.RunID {
		t.Fatal("finalizer did not retain original writer allocation", w, err)
	}
	return finalizationMetadataFixture{rt: rt, binding: binding, request: q, material: material, submission: submission, workspace: w}
}

func publishFinalizationMetadataCrew(t *testing.T, f finalizationMetadataFixture, deny bool) {
	t.Helper()
	current, err := f.rt.root.crew.QueryCurrent(t.Context(), crew.ProjectKey(f.request.Project))
	if err != nil {
		t.Fatal(err)
	}
	agent := f.binding.Crew.Agent
	if f.material.Work.Agent != "" {
		agent = crew.AgentID(f.material.Work.Agent)
	}
	found := false
	for i := range current.Registry.Agents {
		if current.Registry.Agents[i].ID != agent {
			continue
		}
		found = true
		authority := &current.Registry.Agents[i].Tools.Authority
		authority.Deny = slices.DeleteFunc(authority.Deny, func(tool crew.ToolID) bool { return tool == "workspace.write" })
		if deny {
			authority.Deny = append(authority.Deny, "workspace.write")
		}
	}
	if !found {
		t.Fatal("original finalizer Agent missing from current Crew", agent)
	}
	receipt, err := f.rt.root.crew.Publish(t.Context(), crew.PublishCommand{Project: current.Project, Command: crew.CommandID(fmt.Sprintf("metadata-authority-%d-%t", current.Revision, deny)), ExpectedRevision: current.Revision, Registry: current.Registry, Contracts: current.Contracts, Routes: current.Routes})
	if err != nil || receipt.Revision == f.binding.Crew.Revision {
		t.Fatal("current Crew change did not advance beyond cached binding", receipt, err)
	}
}

func finalizationMetadataFiles(t *testing.T, w studio.WorktreeReceipt) map[string][]byte {
	t.Helper()
	files := []string{filepath.Join(filepath.Dir(w.Path), "receipt.json"), filepath.Join(w.GitDir, "index"), filepath.Join(w.GitDir, "HEAD"), filepath.Join(w.Path, "source.txt")}
	written, err := filepath.Glob(filepath.Join(w.Path, "nested", "parents", "*.txt"))
	if err != nil || len(written) != 1 {
		t.Fatal("actual model-written source file missing", written, err)
	}
	files = append(files, written...)
	out := make(map[string][]byte, len(files))
	for _, path := range files {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		out[path] = raw
	}
	return out
}
