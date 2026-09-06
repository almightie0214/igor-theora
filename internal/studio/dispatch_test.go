package studio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestHTTPDispatchDurability(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "dispatch.sqlite")
	db, s := openJournal(t, path)
	c, reserve := selectionFixture(t, s, true)
	secret, err := protectCredential([]byte("fixture-secret"))
	if err != nil {
		t.Skip("native secret backend unavailable")
	}
	if _, err = db.Exec(`INSERT INTO studio_credentials VALUES('opaque','account-a',?)`, secret); err != nil {
		t.Fatal(err)
	}
	selection, reservation, err := s.SelectCall(ctx, c, reserve)
	if err != nil {
		t.Fatal(err)
	}
	fixture, err := os.ReadFile("testdata/openai-chat.json")
	if err != nil {
		t.Fatal(err)
	}
	calls, settled := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("Authorization") != "Bearer fixture-secret" {
			t.Error("missing credential")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(fixture)
	}))
	defer server.Close()
	port := DispatchPort{
		Validate: func(_ context.Context, got ReservationResult) error {
			if got != reservation {
				t.Error("binding mismatch")
			}
			return nil
		},
		Settle: func(_ context.Context, got ReservationResult, evidence DispatchEvidence) error {
			settled++
			if evidence.Output.Outcome != Completed {
				t.Error("false completion")
			}
			return nil
		},
	}
	executor := NewHTTPExecutor(s, port)
	executor.endpoint = server.URL
	input := ChatInput{Model: selection.Binding.Route.Model, Messages: []ChatMessage{{Role: "user", Content: "hello"}}, MaxOutputTokens: 32}
	command := DispatchCommand{Lane: c.Lane, Run: c.Run, Selection: selection.ID, Input: input}
	result, err := executor.Dispatch(ctx, command)
	if err != nil || result.Output.Outcome != Completed || calls != 1 || settled != 1 {
		t.Fatalf("dispatch: %+v %v calls=%d settled=%d", result, err, calls, settled)
	}
	db.Close()
	_, s = openJournal(t, path)
	executor.store = s
	if _, err = executor.Dispatch(ctx, command); err == nil || calls != 1 {
		t.Fatal("duplicate sent", err)
	}
	got, err := s.DispatchEvidence(ctx, c.Lane, c.Run, c.Dispatch)
	if err != nil || got.Output != result.Output {
		t.Fatalf("durability: %+v %v", got, err)
	}
}

func TestHTTPDispatchRejectsMissingReservation(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "dispatch.sqlite"))
	c, _ := selectionFixture(t, s, true)
	executor := NewHTTPExecutor(s, DispatchPort{})
	if _, err := executor.Dispatch(context.Background(), DispatchCommand{Lane: c.Lane, Run: c.Run, Selection: "absent"}); err == nil {
		t.Fatal("unreserved dispatch accepted")
	}
}
