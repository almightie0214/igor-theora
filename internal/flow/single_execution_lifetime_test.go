package flow

import (
	"context"
	"database/sql"
	"errors"
	"testing"
)

func TestJoinedExecutionCannotWriteBeforeObservation(t *testing.T) {
	r, _, command := operationFixture(t)
	q := claimOperation(t, r, command)
	if err := r.ReleaseExecutionResources(t.Context(), ExecutionClaim{Project: q.Project, RunID: q.RunID}); err != nil {
		t.Fatal(err)
	}
	if err := r.WithExecutionClaim(t.Context(), ExecutionClaim{Project: q.Project, RunID: q.RunID}, func() error { return nil }); !errors.Is(err, ErrStaleRun) {
		t.Fatal("ended executor regained authority", err)
	}
	if acquired, err := r.ReserveExecutionOperation(t.Context(), q, "process-after-end", "repo"); acquired || !errors.Is(err, ErrStaleRun) {
		t.Fatal("ended executor reserved new effect", acquired, err)
	}
	assertCount(t, r.store.db.QueryRow(`SELECT count(*) FROM flow_execution_resources WHERE project=? AND run_id=?`, q.Project, q.RunID), 1, "release erased historical resource declaration")
}

func TestIncompleteOperationBlocksReleaseButJoinedUnknownDoesNot(t *testing.T) {
	r, _, command := operationFixture(t)
	q := claimOperation(t, r, command)
	reserveOperation(t, r, q, "process-original", "repo")
	claim := ExecutionClaim{Project: q.Project, RunID: q.RunID}
	if err := r.ReleaseExecutionResources(t.Context(), claim); !errors.Is(err, ErrOperationOwnerActive) {
		t.Fatal("incomplete child lost occupancy", err)
	}
	if !runtimeExecutionLive(&r.store.runtime, claim) {
		t.Fatal("release failure discarded live writer")
	}
	if err := r.SettleExecutionOperation(t.Context(), q, "process-original", false); err != nil {
		t.Fatal(err)
	}
	if err := r.ReleaseExecutionResources(t.Context(), claim); err != nil {
		t.Fatal(err)
	}
	var state string
	if err := r.store.db.QueryRow(`SELECT state FROM flow_execution_operations WHERE project=? AND run_id=? AND operation_id=?`, q.Project, q.RunID, "process-original").Scan(&state); err != nil || state != "unknown" {
		t.Fatal("release rewrote outcome", state, err)
	}
	if runtimeExecutionLive(&r.store.runtime, claim) {
		t.Fatal("joined unknown outcome retained physical occupancy")
	}
}

func TestLateObservationCannotReanimateInterruptedExecution(t *testing.T) {
	for _, beforeReplacement := range []bool{true, false} {
		t.Run(map[bool]string{true: "before-new", false: "after-new"}[beforeReplacement], func(t *testing.T) {
			oldRoot, old, db, policy := callWaitFixture(t)
			oldRoot.Shutdown()
			r, err := Open(t.Context(), db)
			if err != nil {
				t.Fatal(err)
			}
			if err = r.Initialize(t.Context(), policy); err != nil {
				t.Fatal(err)
			}
			result := successResult(old)
			if beforeReplacement {
				if _, err = r.ObserveExecution(t.Context(), result); err != nil {
					t.Fatal(err)
				}
			}
			next, err := r.ClaimProject(t.Context(), ProjectClaimCommand{Project: old.Project, CommandID: "new-after-crash"})
			assertResumedIdentity(t, old, next, err)
			if !beforeReplacement {
				if _, err = r.ObserveExecution(t.Context(), result); err != nil {
					t.Fatal(err)
				}
			}
			if _, err = r.AcceptExecution(t.Context(), result); !errors.Is(err, ErrStaleRun) {
				t.Fatal("late history accepted into new work", err)
			}
			assertRunnerRetiredResultHistory(t, r, result, *next.Request)
			var current string
			var retries int
			if err = r.store.db.QueryRow(`SELECT current_execution,retry_count FROM flow_work_progress WHERE project=? AND workflow_id=? AND id=?`, old.Project, old.WorkflowRun, old.WorkUnit).Scan(&current, &retries); err != nil || current != next.Request.RunID || retries != 0 {
				t.Fatal("late result changed current execution or retry budget", current, retries, err)
			}
			assertCount(t, r.store.db.QueryRow(`SELECT count(*) FROM flow_artifacts WHERE project=? AND producer_run_id=?`, old.Project, old.RunID), 0, "late result published an accepted artifact")
		})
	}
}

func assertRunnerRetiredResultHistory(t *testing.T, r Root, old SettleCommand, current ExecutionRequest) {
	t.Helper()
	runner := &ExecutionRunner{root: r, project: old.Project, ctx: t.Context(), errors: make(chan error, 1)}
	runner.ports.Results = func(_ context.Context, _ ProjectKey) ([]SettleCommand, error) { return []SettleCommand{old}, nil }
	for range 2 {
		if retry, err := runner.replay(false); err != nil || retry {
			t.Fatal("retired result entered runner acceptance retry", retry, err)
		}
	}
	if pending, err := r.pendingExecutionAcceptances(t.Context(), old.Project); err != nil || len(pending) != 0 {
		t.Fatal("retired result remains an acceptance candidate", pending, err)
	}
	select {
	case err := <-runner.Errors():
		t.Fatal("retired history became a runner failure", err)
	default:
	}
	if err := r.WithExecutionClaim(t.Context(), ExecutionClaim{Project: current.Project, RunID: current.RunID}, func() error { return nil }); err != nil {
		t.Fatal("retired result revoked replacement authority", err)
	}
}

func TestFinalizerHandoffCannotSubtractEqualLiveWriter(t *testing.T) {
	r, results := siblingDevelopmentFixture(t)
	source := results[0]
	joinExecutionFixture(t, r, source.Project, source.RunID)
	if _, err := r.SettleDevelopmentResult(t.Context(), source, ""); err != nil {
		t.Fatal(err)
	}
	scope := ExecutionResources{WritePaths: []string{t.TempDir()}}
	if _, err := r.store.db.Exec(`UPDATE flow_development_handoffs SET resources=? WHERE project=? AND source_run=?`, canonicalJSON(scope), source.Project, source.RunID); err != nil {
		t.Fatal(err)
	}
	b, err := r.QueryBundle(t.Context(), source.Project, "goal-id", 0)
	if err != nil {
		t.Fatal(err)
	}
	decision := WorkDecision{Task: b.Tasks[0].ID, WorkUnit: currentFixtureWork(t, r, ExecutionRequest{Project: source.Project, Goal: "goal-id", Task: b.Tasks[0].ID}, WorkID(DevelopmentFinalize))}
	err = r.store.write(t.Context(), func(tx *sql.Tx) error {
		_, _, available, err := selectClaimResource(t.Context(), tx, source.Project, b, []WorkDecision{decision}, nil, []ExecutionResources{scope})
		if available {
			t.Fatal("handoff erased another equal live writer")
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	preview := ExecutionScopePreview{}
	selectScopeCandidates([]scopeCandidate{{Preview: ScopePreviewNode{WorkUnit: decision.WorkUnit}, Resources: scope, Transfer: &scope}}, []ExecutionResources{scope}, scopePreviewSnapshot{}, &preview)
	if len(preview.ClaimCandidates) != 0 {
		t.Fatal("preview subtracted physical writer for a historical handoff")
	}
}
