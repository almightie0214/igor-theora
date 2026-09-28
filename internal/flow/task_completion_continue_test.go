package flow

import (
	"database/sql"
	"errors"
	"reflect"
	"testing"
)

func TestTaskCompletionPrefersVerifiedContinuationAfterFailedAnalysis(t *testing.T) {
	r, c, analysis := taskCompletionRestartFixture(t)
	c.OwnerEvidence.ContinuationReady = true
	before, err := r.QueryTaskCompletionLineage(t.Context(), c.Project, c.Goal, c.Task)
	if err != nil {
		t.Fatal(err)
	}
	out, err := r.RecoverTaskCompletion(t.Context(), c)
	if err != nil || !out.Continued || out.Implement != c.SourceNode {
		t.Fatal("verified work was replaced by fresh work", out, err)
	}
	after, err := r.QueryTaskCompletionLineage(t.Context(), c.Project, c.Goal, c.Task)
	if err != nil || !reflect.DeepEqual(before.Runs, after.Runs) {
		t.Fatal("original outcomes changed", after, err)
	}
	var state NodeState
	if err = r.store.db.QueryRow(`SELECT state FROM flow_nodes WHERE project=? AND graph_id=? AND graph_revision=? AND id=?`, c.Project, out.Revision.ID, out.Revision.Revision, analysis).Scan(&state); err != nil || state != NodeSkipped {
		t.Fatal(state, err)
	}
	assertTaskCompletionContinuationClaim(t, r, c)
	if replay, err := r.RecoverTaskCompletion(t.Context(), c); err != nil || !reflect.DeepEqual(replay, out) {
		t.Fatal("replay changed decision", replay, err)
	}
}

func TestTaskCompletionStartSourceBindingRequiresExactResult(t *testing.T) {
	start := ExecutionStartReceipt{Kind: "execution_start", Target: ExecutionTarget{Project: "p"}, Paths: []TaskCompletionPath{{Sources: []ExecutionStartSource{{Run: "source", ResultDigest: [32]byte{1}}}}}}
	digest := [32]byte{1}
	if _, err := decodeExecutionStartSource(canonicalJSON(start), digest[:], "p", "source"); err != nil {
		t.Fatal("completion intent was not recognized", err)
	}
	digest[0] = 2
	if _, err := decodeExecutionStartSource(canonicalJSON(start), digest[:], "p", "source"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("different result authorized", err)
	}
}

func assertTaskCompletionContinuationClaim(t *testing.T, r Root, c TaskCompletionRecoveryCommand) {
	t.Helper()
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "continue-original"})
	if err != nil || claim.Request == nil || claim.Request.Node != c.SourceNode || claim.Request.ContinuationRun != c.SourceRun || claim.Request.FreshRecovery != nil {
		t.Fatal("continuation lineage lost", claim, err)
	}
}
