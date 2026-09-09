package studio

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestRotationObservationsPinnedHistoryAndReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "observations.sqlite")
	db, s := openJournal(t, path)
	c, port := selectionFixture(t, s, true)
	selected, reserved, err := s.SelectCall(ctx, c, port)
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
	if _, err = s.PublishRotation(ctx, admin, RotationCommand{Command: "update", Provider: "openai", ExpectedRevision: 1, Mode: RotationHeadroom}); err != nil {
		t.Fatal(err)
	}
	c.Invocation, c.Dispatch = "second", "second"
	if _, _, err = s.SelectCall(ctx, c, port); err != nil {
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

func assertRotationObservationBinding(t *testing.T, item SelectionObservation, selected SelectionReceipt, reserved ReservationResult) {
	t.Helper()
	if item.ID != selected.ID || item.ReservationID != reserved.ReservationID || item.FixedAccount != "account-a" || item.AdmittedPolicyRevision != "1" || item.Policy.Revision != 1 || item.Effect != "no_dispatch_evidence" {
		t.Fatalf("lost binding: %+v", item)
	}
}

func assertRotationObservationPage(t *testing.T, s *Store, admin PolicyCaller, page RotationObservations, token string) {
	t.Helper()
	next, err := s.QueryRotationObservations(context.Background(), admin, page.Next, 1)
	if err != nil || next.More || len(next.Entries) != 1 || next.Entries[0].Policy.Revision != 1 {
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
		d := DispatchEvidence{OAuth: &OAuthDispatchEvidence{}}
		d.OAuth.NoDispatch = effect == "not_dispatched"
		d.OAuth.Result.Invocation = "invocation"
		d.OAuth.Result.Terminal.Effect = effect
		d.OAuth.Result.Content = []InvocationContent{{}}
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
