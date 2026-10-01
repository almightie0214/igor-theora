package studio

import (
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestSessionRecoveryAdmissionReplayRetainsSourceAndReason(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "recovery.sqlite"))
	first := admitSourceTools(t, s, "head-recovery", []string{"source.read"})
	view, _ := contextPagingHead(t, s, first)
	if _, err := s.db.Exec(`DELETE FROM studio_session_heads WHERE session_id=?`, first.Admission.Session); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SessionHead(t.Context(), first.Admission.Lane.Room.Project, first.Admission.Session); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("query repaired missing head", err)
	}
	c := sessionRecoveryAdmission(t, first)
	for range 2 {
		next, err := admitSessionFixture(s, t.Context(), c)
		if err != nil || next.Admission.SessionSource == nil || next.Admission.SessionSource.View != view.ID || next.Admission.SessionRecoveryReason != "session_head_restored_from_source_ledger" {
			t.Fatal("recovery/replay changed source", next, err)
		}
	}
}

func TestSessionRecoveryWithoutLedgerRebuildsExplicitWorkContext(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "rebuild.sqlite"))
	first := admitSourceTools(t, s, "context-rebuild", []string{"source.read"})
	c := sessionRecoveryAdmission(t, first)
	var saved RunManifest
	for range 2 {
		next, err := admitSessionFixture(s, t.Context(), c)
		if err != nil || next.Admission.SessionSource != nil || next.Admission.SessionRecoveryReason != "session_context_unavailable_rebuilt_from_retained_work" {
			t.Fatal("rebuild/replay lost recovery decision", next, err)
		}
		if saved.ID != "" && !reflect.DeepEqual(saved, next) {
			t.Fatal("admission replay changed recovery evidence")
		}
		saved = next
	}
	base, err := protectedTaskBase(saved.Admission)
	if err != nil || !strings.Contains(string(base), c.Origin.WorkExecution.ContextSourceRun) || !strings.Contains(string(base), saved.Admission.SessionRecoveryReason) {
		t.Fatal("rebuilt context omitted explicit retained work source", string(base), err)
	}
}

func TestSessionContinuationPublishesAfterTwoContextlessAttempts(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "contextless-attempts.sqlite"))
	first := admitSourceTools(t, s, "contextless-source", []string{"source.read"})
	head, _ := contextPagingHead(t, s, first)
	previous := first
	for i := 1; i <= 3; i++ {
		command := sessionRecoveryAdmission(t, previous)
		command.Origin.WorkExecution.RunID = fmt.Sprintf("contextless-attempt-%d", i)
		next, err := admitSessionFixture(s, t.Context(), command)
		if err != nil {
			t.Fatal("same Session admission", err)
		}
		previous = next
	}
	command := sessionRecoveryAdmission(t, previous)
	command.Origin.WorkExecution.RunID = "contextless-stale-attempt"
	stale, err := admitSessionFixture(s, t.Context(), command)
	if err != nil {
		t.Fatal("concurrent stale admission", err)
	}
	next := head
	next.Run, next.ID, next.Previous, next.ManifestDigest = previous.ID, "", "", previous.Digest
	if err = s.transaction(t.Context(), func(tx *sql.Tx) error { return saveContextView(t.Context(), tx, &next) }); err != nil {
		t.Fatalf("first publication after two contextless attempts: source=%v error=%v", previous.Admission.SessionSource, err)
	}
	current, err := s.SessionHead(t.Context(), first.Admission.Lane.Room.Project, first.Admission.Session)
	if err != nil || current.Run != previous.ID || current.View != next.ID || current.Revision != 2 {
		t.Fatal("publication did not extend original Session head", current, err)
	}
	original, err := s.SessionRunHead(t.Context(), first.Admission.Lane.Room.Project, first.ID)
	if err != nil || original.View != head.ID || original.Revision != 1 {
		t.Fatal("publication changed retained source ledger", original, err)
	}
	loser := head
	loser.Run, loser.ID, loser.ManifestDigest = stale.ID, "", stale.Digest
	if err = s.transaction(t.Context(), func(tx *sql.Tx) error { return saveContextView(t.Context(), tx, &loser) }); !errors.Is(err, ErrConflict) {
		t.Fatal("stale writer advanced original Session", err)
	}
}

func TestContextlessContinuationRejectsChangedAuthenticatedHead(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "contextless-stale-head.sqlite"))
	first := admitSourceTools(t, s, "contextless-stale-source", []string{"source.read"})
	head, _ := contextPagingHead(t, s, first)
	empty, err := admitSessionFixture(s, t.Context(), sessionRecoveryAdmission(t, first))
	if err != nil {
		t.Fatal(err)
	}
	updated := head
	updated.ID, updated.Previous, updated.RemainingWork = "", head.ID, "source advanced after admission"
	if err = s.transaction(t.Context(), func(tx *sql.Tx) error { return saveContextView(t.Context(), tx, &updated) }); err != nil {
		t.Fatal(err)
	}
	command := sessionRecoveryAdmission(t, empty)
	command.Origin.WorkExecution.RunID = "contextless-stale-continuation"
	if _, err = admitSessionFixture(s, t.Context(), command); !errors.Is(err, ErrConflict) {
		t.Fatal("contextless continuation adopted a head newer than its authenticated source", err)
	}
}

func sessionRecoveryAdmission(t *testing.T, first RunManifest) AdmissionCommand {
	t.Helper()
	crew, err := CaptureCrewMaterial(first.Admission.Crew, first.Admission.CrewDigest)
	if err != nil {
		t.Fatal(err)
	}
	origin := first.Admission.Origin
	q := *origin.WorkExecution
	q.ContextSourceRun, q.RunID = q.RunID, "recovered-attempt"
	origin.WorkExecution = &q
	budget := first.Admission.Budget
	budget.PreviousRun = first.ID
	return AdmissionCommand{Lane: first.Admission.Lane, Origin: origin, Crew: crew, Execution: first.Admission.Execution, ContextView: first.Admission.ContextView, Budget: budget}
}
