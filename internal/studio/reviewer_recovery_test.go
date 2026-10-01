package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

func TestReviewerFreshRecoveryKeepsAccountAndExactContinuation(t *testing.T) {
	s, base := reviewerFixture(t)
	for _, source := range []string{"not-admitted", "charged-review", "unknown-effect"} {
		t.Run(source, func(t *testing.T) {
			c, tokens := reviewerRecoveryCommand(t, s, base, source)
			m, err := s.AdmitReviewer(t.Context(), c)
			if source == "unknown-effect" {
				if !errors.Is(err, ErrConflict) {
					t.Fatal("fresh Reviewer bypassed unsettled source", err)
				}
				return
			}
			if err != nil {
				t.Fatal("fresh Reviewer did not seal recovery accounting", err)
			}
			if m.Admission.Recovery == nil || m.Admission.Session != c.Request.SelectedSession || m.Admission.SessionSource != nil {
				t.Fatal("fresh Review lost recovery seal or selected Session")
			}
			assertReviewerPacket(t, c, m.Admission.Review)
			assertFreshReviewerContinuation(t, s, c, m, tokens)
		})
	}
}

func reviewerRecoveryCommand(t *testing.T, s *Store, c ReviewerCommand, source string) (ReviewerCommand, uint64) {
	t.Helper()
	q := &c.Request
	setWorkIdentity(t, q, "review-"+source)
	q.RunID, q.SessionPurpose = "source-"+source, "review:"+source
	q.Checkpoint = nil
	prepareFreshRecoverySession(t, s, &AdmissionCommand{Origin: ExecutionOrigin{WorkExecution: q}})
	var tokens uint64
	if source != "not-admitted" {
		old, err := s.AdmitReviewer(t.Context(), c)
		if err != nil {
			t.Fatal(err)
		}
		tokens = 117
		loop, _, err := s.beginLoop(t.Context(), LoopCommand{Run: old.ID, Lane: old.Admission.Lane})
		if err != nil {
			t.Fatal(err)
		}
		terminal := parkRecoveryReviewer(t, s, old, loop, tokens)
		if source == "unknown-effect" {
			terminal.Budget.UnsettledEffects = []string{"unknown-review-effect"}
			raw, _ := json.Marshal(terminal)
			if _, err := s.db.Exec(`UPDATE studio_loops SET result=? WHERE run_id=?`, raw, old.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	binding := recoveryBinding(*q)
	q.FreshRecovery = &binding
	setWorkIdentity(t, q, "fresh-"+q.WorkUnit)
	q.RunID = "fresh-" + q.RunID
	prepareFreshRecoverySession(t, s, &AdmissionCommand{Origin: ExecutionOrigin{WorkExecution: q}})
	return c, tokens
}

func parkRecoveryReviewer(t *testing.T, s *Store, m RunManifest, r LoopResult, tokens uint64) LoopResult {
	t.Helper()
	r.Run, r.ManifestDigest, r.Outcome = m.ID, m.Digest, "budget_exhausted"
	r.Progress = ProgressCheckpoint{Step: 1, Report: "reviewed current candidate file"}
	r.Budget.InputTokens = tokens
	if err := s.recordBudget(t.Context(), m.ID, *r.Budget); err != nil {
		t.Fatal(err)
	}
	if err := s.saveLoop(t.Context(), &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func assertFreshReviewerContinuation(t *testing.T, s *Store, c ReviewerCommand, m RunManifest, tokens uint64) {
	t.Helper()
	loop, _, err := s.beginLoop(t.Context(), LoopCommand{Run: m.ID, Lane: m.Admission.Lane})
	if err != nil || loop.Budget.InputTokens != tokens || loop.Budget.Checkpoint != (ProgressCheckpoint{}) {
		t.Fatal("fresh Reviewer lost cumulative usage or imported old progress", err)
	}
	assertRecoveryReviewerReplay(t, s, c, m)
	terminal := parkRecoveryReviewer(t, s, m, loop, tokens+13)
	c.Request.ContinuationRun, c.Request.RunID = c.Request.RunID, "continue-"+c.Request.RunID
	c.Request.ContextSourceRun, c.Request.WorkspaceSourceRun, c.Request.AccountingSourceRun = c.Request.ContinuationRun, c.Request.ContinuationRun, c.Request.ContinuationRun
	c.Request.Checkpoint, _ = json.Marshal(terminal.Progress)
	next, err := s.AdmitReviewer(t.Context(), c)
	if err != nil || next.Admission.Recovery == nil || next.Admission.Recovery.PreviousRun != m.ID || next.Admission.Session != m.Admission.Session {
		t.Fatal("fresh Review exact continuation lost its sealed account/Session", err)
	}
	continued, _, err := s.beginLoop(t.Context(), LoopCommand{Run: next.ID, Lane: next.Admission.Lane})
	if err != nil || continued.Budget.Identity != terminal.Budget.Identity || continued.Budget.InputTokens != tokens+13 || continued.Budget.Checkpoint != terminal.Progress {
		t.Fatal("Review continuation reset usage or current checkpoint", err)
	}
	assertRecoveryReviewerReplay(t, s, c, next)
}

func TestFreshWorkAdmissionPreservesReviewerHandoffCurrentFence(t *testing.T) {
	f := newReviewerHandoffFixture(t)
	handoff, err := f.store.reviewerHandoff(t.Context(), f.implementation, f.reference, f.candidate, false)
	if err != nil {
		t.Fatal(err)
	}
	c := freshHandoffAdmissionFixture(t, f)
	q := c.Origin.WorkExecution
	binding := recoveryBinding(*q)
	q.FreshRecovery = &binding
	setWorkIdentity(t, q, "fresh-guarded-review")
	q.RunID = "fresh-guarded-review-run"
	prepareFreshRecoverySession(t, f.store, &c)
	c.current = func(ctx context.Context, tx *sql.Tx) error {
		return validateReviewerHandoffCurrentTx(ctx, tx, f.project, handoff)
	}
	if _, err = f.store.ProjectSource(t.Context(), ProjectSourceCommand{Project: f.project, Command: "fresh-review-revoke", Kind: "knowledge", Lineage: "review-handoff-source", Revision: f.source.Revision}); err != nil {
		t.Fatal(err)
	}
	if _, err = f.store.AdmitFreshWork(t.Context(), c); !errors.Is(err, ErrConflict) {
		t.Fatal("fresh accounting preparation discarded the handoff-current fence", err)
	}
	if _, err = f.store.WorkExecutionManifest(t.Context(), q.Project, q.RunID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("rejected handoff still persisted a Reviewer admission", err)
	}
}

func assertRecoveryReviewerReplay(t *testing.T, s *Store, c ReviewerCommand, expected RunManifest) {
	t.Helper()
	replayed, err := s.AdmitReviewer(t.Context(), c)
	if err != nil || !reflect.DeepEqual(replayed, expected) {
		t.Fatal("Reviewer replay changed admitted bytes", err)
	}
}

func freshHandoffAdmissionFixture(t *testing.T, f reviewerHandoffFixture) AdmissionCommand {
	t.Helper()
	m, err := f.store.RunManifest(t.Context(), f.project, f.implementation.Provenance.SourceAgentRun)
	if err != nil {
		t.Fatal(err)
	}
	crew, err := CaptureCrewMaterial(m.Admission.Crew, m.Admission.CrewDigest)
	if err != nil {
		t.Fatal(err)
	}
	q := *m.Admission.Origin.WorkExecution
	q.RunID = "not-admitted-handoff-source"
	setWorkIdentity(t, &q, "not-admitted-handoff-work")
	return AdmissionCommand{Lane: m.Admission.Lane, Origin: ExecutionOrigin{Kind: OriginWorkExecution, WorkExecution: &q}, Crew: crew, Execution: m.Admission.Execution, ContextView: "fresh-handoff-review", Budget: m.Admission.Budget}
}
