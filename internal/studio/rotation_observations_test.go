package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCallHistoryDoesNotConsumeRoleConfiguration(t *testing.T) {
	crew := json.RawMessage(`{"Route":{"FixedAccount":"past-account","ApprovedPool":null,"CatalogRevisions":null}}`)
	admission, _ := json.Marshal(AdmissionSnapshot{Crew: crew})
	before := bytes.Clone(admission)
	selected, _ := json.Marshal(SelectionReceipt{ID: "selection", Binding: CallBinding{Route: SelectionRoute{Account: "actual-account"}}})
	reserved, _ := json.Marshal(CallOperation{OperationID: "reservation"})
	dispatch, _ := json.Marshal(DispatchEvidence{Invocation: &InvocationDispatchEvidence{NoDispatch: true}})
	got, err := selectionObservation(selected, admission, reserved, dispatch)
	if err != nil || got.Route.Account != "actual-account" || got.OperationID != "reservation" || got.Effect != "not_dispatched" {
		t.Fatalf("call provenance depends on obsolete role fields: %+v %v", got, err)
	}
	if !bytes.Equal(before, admission) {
		t.Fatal("history read rewrote admission")
	}
	var executable struct{ Route admittedRoute }
	if json.Unmarshal(crew, &executable) == nil {
		t.Fatal("obsolete role fields accepted for execution")
	}
}

func TestRotationObservationsPinnedHistoryAndReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "observations.sqlite")
	db, s := openJournal(t, path)
	c, _ := selectionFixture(t, s, true)
	selected, reserved, err := s.SelectCall(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	admin := PolicyCaller{Principal: "admin", Administrator: true}
	if _, err = s.QueryRotationObservations(ctx, PolicyCaller{}, 0, 1); !errors.Is(err, ErrPolicyAuthority) {
		t.Fatal(err)
	}
	first, err := s.QueryRotationObservations(ctx, admin, 0, 1)
	if err != nil || len(first.Entries) != 1 {
		t.Fatalf("query: %+v %v", first, err)
	}
	assertRotationObservationBinding(t, first.Entries[0], selected, reserved)
	if _, err = s.PublishRotation(ctx, admin, RotationCommand{Command: "update", Provider: "openai", ExpectedRevision: 1, Mode: RotationSequential}); err != nil {
		t.Fatal(err)
	}
	c.Invocation, c.Dispatch = "second", "second"
	if _, _, err = s.SelectCall(ctx, c); err != nil {
		t.Fatal(err)
	}
	page, err := s.QueryRotationObservations(ctx, admin, 0, 1)
	if err != nil || !page.More || !reflect.DeepEqual(first.Entries, page.Entries) {
		t.Fatalf("page: %+v %v", page, err)
	}
	assertRotationObservationPage(t, s, admin, page, selected.Binding.ClaimToken)
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	_, s = openJournal(t, path)
	reopened, err := s.QueryRotationObservations(ctx, admin, 0, 1)
	if err != nil || !reflect.DeepEqual(page, reopened) {
		t.Fatalf("reopen: %+v %v", reopened, err)
	}
}

func assertRotationObservationBinding(t *testing.T, item SelectionObservation, selected SelectionReceipt, reserved CallOperation) {
	t.Helper()
	if item.ID != selected.ID || item.OperationID != reserved.OperationID || item.Route.Account != "account-a" || item.Policy.Revision != 1 || item.Effect != "no_dispatch_evidence" {
		t.Fatalf("lost binding: %+v", item)
	}
}

func assertRotationObservationPage(t *testing.T, s *Store, admin PolicyCaller, page RotationObservations, token string) {
	t.Helper()
	next, err := s.QueryRotationObservations(context.Background(), admin, page.Next, 1)
	if err != nil || next.More || len(next.Entries) != 1 || next.Entries[0].Policy.Revision != 2 {
		t.Fatalf("next: %+v %v", next, err)
	}
	raw, _ := json.Marshal(page)
	for _, forbidden := range []string{"ClaimToken", "CredentialRevision", token} {
		if forbidden != "" && strings.Contains(string(raw), forbidden) {
			t.Fatal("private binding leaked", forbidden)
		}
	}
}

func TestRotationObservationEffectAndUsageProjection(t *testing.T) {
	selected, _ := json.Marshal(SelectionReceipt{Binding: CallBinding{ClaimToken: "private-claim"}})
	admission, _ := json.Marshal(AdmissionSnapshot{Crew: json.RawMessage(`{"Route":{}}`)})
	for _, effect := range []string{"unknown", "ended", "not_dispatched"} {
		d := DispatchEvidence{Invocation: &InvocationDispatchEvidence{}}
		d.Invocation.NoDispatch = effect == "not_dispatched"
		d.Invocation.Result.Invocation = "invocation"
		d.Invocation.Result.Terminal.Effect = effect
		d.Invocation.Result.Content = []InvocationContent{{}}
		raw, _ := json.Marshal(d)
		got, err := selectionObservation(selected, admission, nil, raw)
		if err != nil || got.Effect != effect || got.Usage == nil {
			t.Fatalf("effect: %+v %v", got, err)
		}
		public, _ := json.Marshal(got)
		if strings.Contains(string(public), "private-claim") || strings.Contains(string(public), "Content") {
			t.Fatal("private evidence leaked")
		}
	}
}
