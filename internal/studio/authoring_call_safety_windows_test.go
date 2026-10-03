package studio

import (
	"database/sql"
	"encoding/json"
	"errors"
	"sync"
	"testing"
)

func selectedAuthoringFixture(t *testing.T) (*Store, AuthoringCallRequest, CallOwner, SelectionReceipt, string) {
	t.Helper()
	s, c := authoringCallFixture(t)
	revision, err := s.recordAuthoringCall(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	owner, route, input, err := authoringCallInput(c, revision)
	if err != nil {
		t.Fatal(err)
	}
	selected, err := s.selectAuthoringCall(t.Context(), c, owner, route, allowAuthoringFixture)
	if err != nil {
		t.Fatal(err)
	}
	return s, c, owner, selected, input
}

func TestAuthoringNoSendIntentRace(t *testing.T) {
	s, c, owner, selected, input := selectedAuthoringFixture(t)
	var wg sync.WaitGroup
	var closed, intended error
	var first bool
	wg.Add(2)
	go func() { defer wg.Done(); closed = s.closeUnsentAuthoring(t.Context(), selected) }()
	go func() {
		defer wg.Done()
		_, first, _, intended = NewCodexExecutor(s).prepareAuthoringDispatch(t.Context(), c, owner, selected, input, allowAuthoringFixture)
	}()
	wg.Wait()
	if (closed == nil) == (intended == nil) {
		t.Fatal("no-send and intent must have exactly one winner", closed, intended)
	}
	var intents, nosend int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_http_intents`).Scan(&intents); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_http_responses WHERE kind='pre_intent_no_send'`).Scan(&nosend); err != nil {
		t.Fatal(err)
	}
	if intents+nosend != 1 || (intents == 1) != first {
		t.Fatal("exclusive receipt absent", intents, nosend, first)
	}
	if closed == nil {
		if _, _, _, err := NewCodexExecutor(s).prepareAuthoringDispatch(t.Context(), c, owner, selected, input, allowAuthoringFixture); err == nil {
			t.Fatal("closed call later dispatched")
		}
	}
}

func TestAuthoringRejectsChangedResponseBinding(t *testing.T) {
	changes := map[string]func(*DispatchEvidence){
		"context": func(out *DispatchEvidence) { out.Binding.View = "foreign" },
		"grant":   func(out *DispatchEvidence) { out.OAuth.Grant.PrincipalRef = "foreign" },
		"wire":    func(out *DispatchEvidence) { out.OAuth.WireDigest[0]++ },
		"request": func(out *DispatchEvidence) { out.Invocation.Request.Instructions = []string{"foreign"} },
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			s, c, owner, selected, input := selectedAuthoringFixture(t)
			out, _, _, err := NewCodexExecutor(s).prepareAuthoringDispatch(t.Context(), c, owner, selected, input, allowAuthoringFixture)
			if err != nil {
				t.Fatal(err)
			}
			change(&out)
			if err := s.saveDispatch(t.Context(), out); !errors.Is(err, ErrConflict) {
				t.Fatal("altered binding accepted", err)
			}
			var count int
			if err := s.db.QueryRow(`SELECT count(*) FROM studio_http_responses`).Scan(&count); err != nil || count != 0 {
				t.Fatal("response persisted", count, err)
			}
		})
	}
}

func TestAuthoringLateResponseOriginalRevision(t *testing.T) {
	s, c, owner, selected, input := selectedAuthoringFixture(t)
	out, _, _, err := NewCodexExecutor(s).prepareAuthoringDispatch(t.Context(), c, owner, selected, input, allowAuthoringFixture)
	if err != nil {
		t.Fatal(err)
	}
	edit := authoringEditFixture()
	edit.Project = c.Project
	edit.ExpectedRevision = 1
	edit.Command = "new-head"
	edit.Draft.Goal.Title = "New goal"
	edit.Draft.GoalRevision = 2
	if _, err := s.SaveAuthoringDraft(t.Context(), edit); err != nil {
		t.Fatal(err)
	}
	out.Invocation.NoDispatch = true
	if err := s.saveDispatch(t.Context(), out); err != nil {
		t.Fatal("late original settlement blocked", err)
	}
	if err := s.saveDispatch(t.Context(), out); err != nil {
		t.Fatal("response replay", err)
	}
	got, err := s.QueryAuthoringCall(t.Context(), c.Project, c.Principal, c.Request)
	if err != nil || got.CallID != selected.ID || got.State != "not_dispatched" {
		t.Fatal(got, err)
	}
	var count int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_http_responses`).Scan(&count); err != nil || count != 1 {
		t.Fatal("duplicate settlement", count, err)
	}
}

func TestAuthoringResponseFailureDoesNotSettle(t *testing.T) {
	s, c, owner, selected, input := selectedAuthoringFixture(t)
	out, _, _, err := NewCodexExecutor(s).prepareAuthoringDispatch(t.Context(), c, owner, selected, input, allowAuthoringFixture)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`CREATE TRIGGER fixture_lost_response BEFORE INSERT ON studio_http_responses BEGIN SELECT RAISE(ABORT,'fixture'); END`); err != nil {
		t.Fatal(err)
	}
	out.Invocation.NoDispatch = true
	if err := s.saveDispatch(t.Context(), out); err == nil {
		t.Fatal("injected failure not observed")
	}
	got, err := s.QueryAuthoringCall(t.Context(), c.Project, c.Principal, c.Request)
	if err != nil || got.State != "response_unknown" {
		t.Fatal("failed write became settled", got, err)
	}
	err = s.transaction(t.Context(), func(tx *sql.Tx) error {
		var raw []byte
		if err := tx.QueryRow(`SELECT evidence FROM studio_http_intents`).Scan(&raw); err != nil {
			return err
		}
		var original DispatchEvidence
		if err := json.Unmarshal(raw, &original); err != nil {
			return err
		}
		if original.Invocation.NoDispatch {
			t.Error("intent rewritten")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
