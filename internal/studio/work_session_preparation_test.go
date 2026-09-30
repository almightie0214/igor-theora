package studio

import (
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
)

func TestSessionPreparationPreservesMultipleSamePurposeWithoutExecution(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "sessions.sqlite"))
	command := PrepareWorkSessionCommand{Project: "p", CommandID: "prepare-A", WorkflowRun: "workflow", Purpose: "implementation", ContextKey: "branch-one", Handoff: WorkSessionHandoff{Goal: "g", Task: "t", Facts: json.RawMessage(`{"goal":"ship the current work","evidence":[]}`)}}
	a, err := s.PrepareWorkSession(t.Context(), command)
	if err != nil {
		t.Fatal(err)
	}
	command.CommandID = "prepare-B"
	b, err := s.PrepareWorkSession(t.Context(), command)
	if err != nil || a.Session == b.Session {
		t.Fatal("same purpose did not preserve independent Sessions", a, b, err)
	}
	replay, err := s.PrepareWorkSession(t.Context(), command)
	if err != nil || !reflect.DeepEqual(b, replay) {
		t.Fatal("replay allocated another Session", replay, err)
	}
	command.Handoff.Facts = json.RawMessage(`{"changed":true}`)
	if _, err = s.PrepareWorkSession(t.Context(), command); !errors.Is(err, ErrConflict) {
		t.Fatal("changed handoff replay accepted", err)
	}
	var sessions, runs, heads int
	if err = s.db.QueryRow(`SELECT (SELECT count(*) FROM studio_sessions),(SELECT count(*) FROM studio_runs),(SELECT count(*) FROM studio_session_heads)`).Scan(&sessions, &runs, &heads); err != nil || sessions != 2 || runs != 0 || heads != 0 {
		t.Fatal("metadata preparation started execution", sessions, runs, heads, err)
	}
	if _, err = s.SessionHead(t.Context(), "p", b.Session); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("query invented a head", err)
	}
}

func TestAdmissionRequiresExactPreparedSessionAndSelection(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "admission.sqlite"))
	c := manifestFixture(t, s)
	if _, err := s.Admit(t.Context(), c); err == nil {
		t.Fatal("admission implicitly chose a Session")
	}
	m, err := admitSessionFixture(s, t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	q := *m.Admission.Origin.WorkExecution
	q.RunID = "other-run"
	q.SelectedSession = "other-session"
	c.Origin.WorkExecution = &q
	if _, err = s.Admit(t.Context(), c); !errors.Is(err, ErrConflict) {
		t.Fatal("foreign selected Session admitted", err)
	}
	q.SelectedSession = m.Admission.Session
	q.SessionHandoffDigest[0] ^= 1
	if _, err = s.Admit(t.Context(), c); !errors.Is(err, ErrConflict) {
		t.Fatal("changed preparation admitted", err)
	}
}
