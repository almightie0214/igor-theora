package studio

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"
)

func TestFreshAdmissionSeparatesProgressFromAccounting(t *testing.T) {
	s, c, old, prior := admittedProgressFixture(t)
	var before []byte
	if err := s.db.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, old.ID).Scan(&before); err != nil {
		t.Fatal(err)
	}
	fresh, err := s.AdmitFreshWork(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	r, started, err := s.beginLoop(t.Context(), LoopCommand{Run: fresh.ID, Lane: fresh.Admission.Lane})
	if err != nil || !started {
		t.Fatal(started, err)
	}
	if r.Budget.CheckpointRun != "" || r.Budget.Checkpoint != (ProgressCheckpoint{}) || r.Budget.RemainingWork != "execute admitted WorkExecution" {
		t.Fatalf("fresh inherited previous instructions: %+v", r.Budget)
	}
	if r.Budget.Identity != prior.Budget.Identity || r.Budget.InputTokens != prior.Budget.InputTokens || !reflect.DeepEqual(r.Budget.InvocationMeters, prior.Budget.InvocationMeters) {
		t.Fatal("fresh reset accounting")
	}
	var after []byte
	if err = s.db.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, old.ID).Scan(&after); err != nil || !bytes.Equal(before, after) {
		t.Fatal("old immutable result changed", err)
	}
}

func admittedProgressFixture(t *testing.T) (*Store, AdmissionCommand, RunManifest, LoopResult) {
	t.Helper()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "admitted-progress.sqlite"))
	initial := manifestFixture(t, s)
	old, prior := admitWorkflowBudgetLoop(t, s, initial)
	prior.Progress = ProgressCheckpoint{Step: 3, Report: "submit the old candidate"}
	prior.Budget.Checkpoint, prior.Budget.CheckpointRun = prior.Progress, old.ID
	prior.Budget.InputTokens = 123
	prior.Budget.RemainingWork = "submit the old candidate"
	if err := s.recordBudget(t.Context(), old.ID, *prior.Budget); err != nil {
		t.Fatal(err)
	}
	if err := s.saveLoop(t.Context(), &prior); err != nil {
		t.Fatal(err)
	}
	c := recoveryCommand(t, old, initial.Crew)
	c.Origin.WorkExecution.RemainingWork = ""
	c.Origin.WorkExecution.ContextKey = "restart/family"
	q := c.Origin.WorkExecution
	p, err := s.PrepareWorkSession(t.Context(), PrepareWorkSessionCommand{Project: q.Project, CommandID: "restart-context", WorkflowRun: q.WorkflowRun, Purpose: q.SessionPurpose, ContextKey: q.ContextKey, Handoff: WorkSessionHandoff{Goal: q.Goal, Task: q.Task, Facts: json.RawMessage(`{}`)}})
	if err != nil {
		t.Fatal(err)
	}
	bindFixtureSessionPreparation(q, p)
	return s, c, old, prior
}

func TestFreshAdmissionReplayAndContinuationKeepNewProgress(t *testing.T) {
	s, c, _, _ := admittedProgressFixture(t)
	fresh, err := s.AdmitFreshWork(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	command := LoopCommand{Run: fresh.ID, Lane: fresh.Admission.Lane}
	r, started, err := s.beginLoop(t.Context(), command)
	if err != nil || !started {
		t.Fatal(started, err)
	}
	r.Run, r.ManifestDigest, r.Outcome = fresh.ID, fresh.Digest, "parked"
	r.Progress = ProgressCheckpoint{Step: 2, Report: "new candidate ready"}
	r.Budget.Checkpoint, r.Budget.CheckpointRun = r.Progress, fresh.ID
	r.Budget.RemainingWork = "validate the new candidate"
	if err = s.recordBudget(t.Context(), fresh.ID, *r.Budget); err != nil {
		t.Fatal(err)
	}
	if err = s.saveLoop(t.Context(), &r); err != nil {
		t.Fatal(err)
	}
	replayed, started, err := s.beginLoop(t.Context(), command)
	if err != nil || started || replayed.Budget.Checkpoint != r.Progress || replayed.Budget.RemainingWork != r.Budget.RemainingWork {
		t.Fatal("same Run replay erased fresh progress", replayed, err)
	}
	assertAdmittedProgressContinuation(t, s, c, fresh, r)
}

func assertAdmittedProgressContinuation(t *testing.T, s *Store, c AdmissionCommand, fresh RunManifest, r LoopResult) {
	t.Helper()
	q := *fresh.Admission.Origin.WorkExecution
	q.ContextSourceRun, q.WorkspaceSourceRun, q.RunID = q.RunID, q.RunID, "fresh-normal-resume"
	q.RemainingWork = r.Budget.RemainingWork
	q.Checkpoint, _ = json.Marshal(r.Progress)
	c.Origin.WorkExecution, c.Execution = &q, fresh.Admission.Execution
	next, err := s.AdmitWorkContinuation(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	continued, _, err := s.beginLoop(t.Context(), LoopCommand{Run: next.ID, Lane: next.Admission.Lane})
	if err != nil || continued.Budget.Checkpoint != r.Progress || continued.Budget.CheckpointRun != fresh.ID || continued.Budget.RemainingWork != q.RemainingWork {
		t.Fatal("normal resume lost newly admitted progress", continued, err)
	}
}
