package flow

import (
	"crypto/sha256"
	"database/sql"
	"testing"
)

func TestKnowledgeReconcilePublishAndRevokeAreIdempotent(t *testing.T) {
	candidate := LearningCandidateReference{ID: "learning-one", CandidateDigest: [32]byte{1}, EvidenceDigest: [32]byte{2}, Visibility: "shared", Candidate: []byte(`{"lesson":"keep it small"}`), PublicationAuthorized: true}
	assertKnowledgePublishReplay(t, candidate)
	assertKnowledgeRevokeReplay(t, candidate)
}

func assertKnowledgePublishReplay(t *testing.T, candidate LearningCandidateReference) {
	t.Helper()
	r, c := startReviewSettlementWithGate(t, developmentSettlementBundle(), "pass", []LearningCandidateReference{candidate})
	setReviewFixtureVerdict(&c)
	var verdict ReviewVerdict
	if err := decodeReviewJSON(c.Outputs[0].Payload, &verdict); err != nil {
		t.Fatal(err)
	}
	verdict.LearningDecisions = []LearningCandidateDecision{{ID: candidate.ID, CandidateDigest: candidate.CandidateDigest, EvidenceDigest: candidate.EvidenceDigest, PolicyDigest: "policy", Decision: LearningAccepted, Candidate: candidate.Candidate, Visibility: candidate.Visibility}}
	c.Outputs[0].Payload = canonicalJSON(verdict)
	c.Outputs[0].Digest = sha256.Sum256(c.Outputs[0].Payload)
	if _, err := r.SettleDevelopmentResult(t.Context(), c, "seed"); err != nil {
		t.Fatal(err)
	}
	pending, err := r.PendingKnowledgeReconciliations(t.Context(), c.Project)
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending: %+v %v", pending, err)
	}
	if pending[0].ReviewRun != c.RunID || pending[0].Decision != LearningAccepted {
		t.Fatalf("failed-code learning provenance lost: %+v", pending[0])
	}
	command := KnowledgePublishCommand{Project: c.Project, CommandID: "publish-learning", Pending: pending[0]}
	first, err := r.PublishKnowledge(t.Context(), command)
	if err != nil {
		t.Fatal(err)
	}
	again, err := r.PublishKnowledge(t.Context(), command)
	if err != nil || first != again {
		t.Fatalf("publish replay: %+v %+v %v", first, again, err)
	}
	assertKnowledgeEvidenceRevoke(t, r, c.Project, candidate, pending[0])
}

func assertKnowledgeEvidenceRevoke(t *testing.T, r Root, project ProjectKey, candidate LearningCandidateReference, pending KnowledgeReconcilePending) {
	t.Helper()
	expired := KnowledgeEvidenceRevokeCommand{Project: project, CommandID: "revoke-expired-evidence", CandidateID: candidate.ID, ExpectedGeneration: pending.Generation, EvidenceDigest: candidate.EvidenceDigest}
	first, err := r.RevokeKnowledgeEvidence(t.Context(), expired)
	if err != nil || first.State != "revoked" {
		t.Fatalf("evidence revoke: %+v %v", first, err)
	}
	again, err := r.RevokeKnowledgeEvidence(t.Context(), expired)
	if err != nil || first != again {
		t.Fatalf("evidence revoke replay: %+v %+v %v", first, again, err)
	}
	page, err := r.QueryProjectKnowledge(t.Context(), project, "", 1)
	if err != nil || len(page) != 1 || page[0].State != "revoked" || page[0].Generation != pending.Generation+1 {
		t.Fatalf("expired evidence remained published: %+v %v", page, err)
	}
}

func assertKnowledgeRevokeReplay(t *testing.T, candidate LearningCandidateReference) {
	t.Helper()
	r, c := startReviewSettlementWithGate(t, developmentSettlementBundle(), "pass", []LearningCandidateReference{candidate})
	setReviewFixtureVerdict(&c)
	var verdict ReviewVerdict
	if err := decodeReviewJSON(c.Outputs[0].Payload, &verdict); err != nil {
		t.Fatal(err)
	}
	verdict.LearningDecisions = []LearningCandidateDecision{{ID: candidate.ID, CandidateDigest: candidate.CandidateDigest, EvidenceDigest: candidate.EvidenceDigest, PolicyDigest: "policy", Decision: LearningRejected, Candidate: candidate.Candidate, Visibility: candidate.Visibility}}
	c.Outputs[0].Payload = canonicalJSON(verdict)
	c.Outputs[0].Digest = sha256.Sum256(c.Outputs[0].Payload)
	if _, err := r.SettleDevelopmentResult(t.Context(), c, "seed"); err != nil {
		t.Fatal(err)
	}
	pending, err := r.PendingKnowledgeReconciliations(t.Context(), c.Project)
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending revoke: %+v %v", pending, err)
	}
	revoke := KnowledgeRevokeCommand{Project: c.Project, CommandID: "revoke-learning", Pending: pending[0]}
	if _, err = r.RevokeKnowledge(t.Context(), revoke); err != nil {
		t.Fatal(err)
	}
	if _, err = r.RevokeKnowledge(t.Context(), revoke); err != nil {
		t.Fatal("revoke replay", err)
	}
	page, err := r.QueryProjectKnowledge(t.Context(), c.Project, "", 10)
	if err != nil || len(page) != 1 || page[0].State != "revoked" {
		t.Fatalf("revoked knowledge query: %+v %v", page, err)
	}
	var published int
	if err = r.store.db.QueryRow(`SELECT count(*) FROM flow_project_knowledge WHERE project=? AND candidate_id=? AND state='published'`, c.Project, candidate.ID).Scan(&published); err != nil || published != 0 {
		t.Fatalf("rejected candidate was published: %d %v", published, err)
	}
}

func TestKnowledgeProjectionFailureDoesNotRollBackReviewSettlement(t *testing.T) {
	candidate := LearningCandidateReference{ID: "learning-failure", CandidateDigest: [32]byte{3}, EvidenceDigest: [32]byte{4}, Visibility: "shared", Candidate: []byte(`{"lesson":"procedural"}`), PublicationAuthorized: true}
	r, c := startReviewSettlementWithGate(t, developmentSettlementBundle(), "pass", []LearningCandidateReference{candidate})
	setReviewFixtureVerdict(&c)
	var verdict ReviewVerdict
	if err := decodeReviewJSON(c.Outputs[0].Payload, &verdict); err != nil {
		t.Fatal(err)
	}
	verdict.LearningDecisions = []LearningCandidateDecision{{ID: candidate.ID, CandidateDigest: candidate.CandidateDigest, EvidenceDigest: candidate.EvidenceDigest, PolicyDigest: "policy", Decision: LearningAccepted, Candidate: candidate.Candidate, Visibility: candidate.Visibility}}
	c.Outputs[0].Payload = canonicalJSON(verdict)
	c.Outputs[0].Digest = sha256.Sum256(c.Outputs[0].Payload)
	settled, err := r.SettleDevelopmentResult(t.Context(), c, "seed")
	if err != nil || settled.Expansion == nil {
		t.Fatalf("review settlement: %+v %v", settled, err)
	}
	if _, err = r.store.db.Exec(`CREATE TRIGGER reject_knowledge_projection BEFORE INSERT ON flow_project_knowledge BEGIN SELECT RAISE(ABORT,'fixture projection failure'); END`); err != nil {
		t.Fatal(err)
	}
	pending, err := r.PendingKnowledgeReconciliations(t.Context(), c.Project)
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending: %+v %v", pending, err)
	}
	if _, err = r.PublishKnowledge(t.Context(), KnowledgePublishCommand{Project: c.Project, CommandID: "failing-projection", Pending: pending[0]}); err == nil {
		t.Fatal("projection failure hidden")
	}
	bundle, err := r.QueryBundle(t.Context(), c.Project, "goal-id", 0)
	if err != nil || bundle.Tasks[0].Workflow.WorkflowRun != settled.Expansion.WorkflowRun {
		t.Fatalf("projection failure changed settled task: %+v %v", bundle.Tasks[0].Workflow.WorkflowRun, err)
	}
	pending, err = r.PendingKnowledgeReconciliations(t.Context(), c.Project)
	if err != nil || len(pending) != 1 {
		t.Fatalf("projection failure lost retry: %+v %v", pending, err)
	}
}

func TestProjectKnowledgeQueryReturnsBoundedPublishedAndRevokedRows(t *testing.T) {
	candidate := LearningCandidateReference{ID: "learning-query", CandidateDigest: [32]byte{5}, EvidenceDigest: [32]byte{6}, Visibility: "shared", Candidate: []byte(`{"lesson":"query"}`), PublicationAuthorized: true}
	r, c := startReviewSettlementWithGate(t, developmentSettlementBundle(), "pass", []LearningCandidateReference{candidate})
	setReviewFixtureVerdict(&c)
	var verdict ReviewVerdict
	if err := decodeReviewJSON(c.Outputs[0].Payload, &verdict); err != nil {
		t.Fatal(err)
	}
	verdict.LearningDecisions = []LearningCandidateDecision{{ID: candidate.ID, CandidateDigest: candidate.CandidateDigest, EvidenceDigest: candidate.EvidenceDigest, PolicyDigest: "policy", Decision: LearningAccepted, Candidate: candidate.Candidate, Visibility: candidate.Visibility}}
	c.Outputs[0].Payload = canonicalJSON(verdict)
	c.Outputs[0].Digest = sha256.Sum256(c.Outputs[0].Payload)
	if _, err := r.SettleDevelopmentResult(t.Context(), c, "seed"); err != nil {
		t.Fatal(err)
	}
	pending, err := r.PendingKnowledgeReconciliations(t.Context(), c.Project)
	if err != nil || len(pending) != 1 {
		t.Fatal(pending, err)
	}
	if _, err = r.PublishKnowledge(t.Context(), KnowledgePublishCommand{Project: c.Project, CommandID: "publish-query", Pending: pending[0]}); err != nil {
		t.Fatal(err)
	}
	page, err := r.QueryProjectKnowledge(t.Context(), c.Project, "", 1)
	if err != nil || len(page) != 1 || page[0].CandidateID != candidate.ID || page[0].State != "published" || string(page[0].Candidate) != string(candidate.Candidate) {
		t.Fatalf("published query: %+v %v", page, err)
	}
	if _, err = r.QueryProjectKnowledge(t.Context(), c.Project, "", 0); err == nil {
		t.Fatal("unbounded knowledge query accepted")
	}
}

func TestKnowledgeReconcileRejectsOlderDecisionAfterNewerRevoke(t *testing.T) {
	candidate := LearningCandidateReference{ID: "learning-order", CandidateDigest: [32]byte{7}, EvidenceDigest: [32]byte{8}, Visibility: "shared", Candidate: []byte(`{"lesson":"ordered"}`), PublicationAuthorized: true}
	r, c := startReviewSettlementWithGate(t, developmentSettlementBundle(), "pass", []LearningCandidateReference{candidate})
	setReviewFixtureVerdict(&c)
	var verdict ReviewVerdict
	if err := decodeReviewJSON(c.Outputs[0].Payload, &verdict); err != nil {
		t.Fatal(err)
	}
	verdict.LearningDecisions = []LearningCandidateDecision{{ID: candidate.ID, CandidateDigest: candidate.CandidateDigest, EvidenceDigest: candidate.EvidenceDigest, PolicyDigest: "policy", Decision: LearningAccepted, Candidate: candidate.Candidate, Visibility: candidate.Visibility}}
	c.Outputs[0].Payload = canonicalJSON(verdict)
	c.Outputs[0].Digest = sha256.Sum256(c.Outputs[0].Payload)
	if _, err := r.SettleDevelopmentResult(t.Context(), c, "seed"); err != nil {
		t.Fatal(err)
	}
	pending, err := r.PendingKnowledgeReconciliations(t.Context(), c.Project)
	if err != nil || len(pending) != 1 {
		t.Fatal(pending, err)
	}
	newer := pending[0]
	newer.Identity, newer.Generation, newer.Decision = "knowledge-newer-revoke", pending[0].Generation+1, LearningRejected
	if err = r.store.write(t.Context(), func(tx *sql.Tx) error {
		_, insertErr := tx.Exec(`INSERT INTO flow_knowledge_reconcile_pending VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`, newer.Project, newer.Identity, newer.CandidateID, newer.Generation, newer.CandidateDigest[:], newer.EvidenceDigest[:], newer.Decision, newer.PolicyDigest, newer.Candidate, newer.Visibility, newer.ReviewRun, newer.ReviewResultDigest[:], "pending")
		return insertErr
	}); err != nil {
		t.Fatal(err)
	}
	if _, err = r.RevokeKnowledge(t.Context(), KnowledgeRevokeCommand{Project: c.Project, CommandID: "newer-revoke", Pending: newer}); err != nil {
		t.Fatal(err)
	}
	receipt, err := r.PublishKnowledge(t.Context(), KnowledgePublishCommand{Project: c.Project, CommandID: "delayed-accept", Pending: pending[0]})
	if err != nil || receipt.State != "superseded" {
		t.Fatalf("older acceptance was not superseded: %+v %v", receipt, err)
	}
	page, err := r.QueryProjectKnowledge(t.Context(), c.Project, "", 10)
	if err != nil || len(page) != 1 || page[0].State != "revoked" || page[0].Generation != newer.Generation {
		t.Fatalf("older acceptance resurrected knowledge: %+v %v", page, err)
	}
}
