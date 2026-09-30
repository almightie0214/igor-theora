package flow

import (
	"bytes"
	"crypto/sha256"
	"strings"
	"testing"
)

func recoveredConflictResult(t *testing.T, q ExecutionRequest) SettleCommand {
	t.Helper()
	e := IntegrationConflictEvidence{PreparationRun: q.RunID, IntegrationBranchRef: "refs/heads/main", Head: strings.Repeat("a", 40), ImplementationCommit: strings.Repeat("b", 40), MergeBases: []string{strings.Repeat("c", 40)}, Strategy: "git-merge-tree-v1", Effect: "quarantined", Reference: ConflictReference{Object: "retained-owner-conflict", Digest: sha256.Sum256([]byte("original conflict receipt"))}}
	base := successResult(q)
	base.CommandID, base.ResultID = "owner-conflict-"+q.RunID, "owner-conflict-"+q.RunID
	result, err := CompleteDevelopmentPrepareResult(base, q, DevelopmentPrepareEvidence{Conflict: &e.Reference, ConflictEvidence: &e})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestExecutionOperationResultConflictEntersCommonInvestigationWithOriginalFailureDigest(t *testing.T) {
	r, q := ownerPrepareFixture(t)
	source := stoppedOwnerResult(t, r, q, "prepare", false)
	result := recoveredConflictResult(t, q)
	var original []byte
	if err := r.store.db.QueryRow(`SELECT evidence FROM flow_investigations WHERE project=? AND source=?`, q.Project, q.RunID).Scan(&original); err != nil {
		t.Fatal(err)
	}
	var priorArchives int
	if err := r.store.db.QueryRow(`SELECT count(*) FROM flow_events WHERE project=? AND run_id=? AND evidence=?`, q.Project, q.RunID, original).Scan(&priorArchives); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := r.AcceptExecutionOperationResult(t.Context(), source, sha256.Sum256([]byte("owner conflict confirmation")), result, ""); err != nil {
			t.Fatal(err)
		}
		assertCount(t, r.store.db.QueryRow(`SELECT count(*) FROM flow_events WHERE project=? AND run_id=? AND evidence=?`, q.Project, q.RunID, original), priorArchives+1, "original Investigation evidence was changed or archived twice")
	}
	assertOriginalConflictFailure(t, r, source)
	queue, err := r.QueryIntegrationQueue(t.Context(), q.Integration.IntegrationGitTargetKey)
	if err != nil || len(queue) != 1 || queue[0].Reserved {
		t.Fatal("owner-confirmed conflict retained target reservation", queue, err)
	}
	receipt, err := r.RequestInvestigation(t.Context(), InvestigationRequest{Project: q.Project, Source: q.RunID, CommandID: "investigate-owner-conflict"})
	if err != nil {
		t.Fatal(err)
	}
	claim := claimOperation(t, r, ClaimCommand{Project: q.Project, Goal: q.Goal, CommandID: "ordinary-owner-investigation"})
	if claim.WorkUnit != receipt.WorkUnit {
		t.Fatal("conflict bypassed ordinary investigation claim", claim)
	}
	material, err := r.ReadClaimMaterial(t.Context(), claim)
	if err != nil || material.WorkUnit.Investigation == nil || material.WorkUnit.Investigation.Source.ResultDigest != source.ResultDigest {
		t.Fatal("common investigation lost original failure digest", material, err)
	}
}

func assertOriginalConflictFailure(t *testing.T, r Root, source ExecutionOperationSource) {
	t.Helper()
	q := source.Request
	after := readOperationSource(t, r, q, "prepare")
	if !bytes.Equal(after.Result, source.Result) || after.ResultDigest != source.ResultDigest || after.RunState != "suspended" {
		t.Fatal("owner conflict changed original failure evidence", after)
	}
	items, err := r.QueryInvestigations(t.Context(), q.Project)
	if err != nil || len(items) != 1 || items[0].Source.Conflict == nil || items[0].Source.ResultDigest != source.ResultDigest || items[0].Source.Conflict.RunID != q.RunID {
		t.Fatal("conflict did not enter common original-source investigation", items, err)
	}
}

func TestExecutionOperationResultConflictCannotReplaceAdmittedInvestigation(t *testing.T) {
	r, q := ownerPrepareFixture(t)
	source := stoppedOwnerResult(t, r, q, "prepare", false)
	if _, err := r.RequestInvestigation(t.Context(), InvestigationRequest{Project: q.Project, Source: q.RunID, CommandID: "original-analysis"}); err != nil {
		t.Fatal(err)
	}
	var before []byte
	if err := r.store.db.QueryRow(`SELECT evidence FROM flow_investigations WHERE project=? AND source=?`, q.Project, q.RunID).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if _, err := r.AcceptExecutionOperationResult(t.Context(), source, sha256.Sum256([]byte("late conflict")), recoveredConflictResult(t, q), ""); err == nil {
		t.Fatal("late evidence replaced an admitted investigation")
	}
	var after []byte
	if err := r.store.db.QueryRow(`SELECT evidence FROM flow_investigations WHERE project=? AND source=?`, q.Project, q.RunID).Scan(&after); err != nil || !bytes.Equal(before, after) {
		t.Fatal("admitted source changed", err)
	}
	assertCount(t, r.store.db.QueryRow(`SELECT count(*) FROM flow_artifacts WHERE project=? AND producer_run_id=?`, q.Project, q.RunID), 0, "late conflict left an Artifact")
}
