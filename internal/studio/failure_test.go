package studio

import (
	"context"
	"path/filepath"
	"testing"
)

func TestFailureClassificationDoesNotAuthorizeReplay(t *testing.T) {
	for _, tc := range []struct {
		outcome       ChatOutcome
		scope, action string
	}{
		{RateLimited, "group", "cooldown"},
		{AuthenticationFailed, "credential", "authentication_required"},
		{InvalidRequest, "invocation", "correct_input"},
		{ProviderFailure, "provider", "provider_backoff"},
		{EffectUnknown, "invocation", "reconcile"},
		{ProtocolUnknown, "invocation", "reconcile"},
	} {
		d := ClassifyDispatchFailure(DispatchEvidence{Status: 429, Output: ChatOutput{Outcome: tc.outcome}})
		if d.Scope != tc.scope || d.Action != tc.action || !d.ReconciliationRequired {
			t.Fatalf("%s: %+v", tc.outcome, d)
		}
	}
	if d := ClassifyDispatchFailure(DispatchEvidence{Output: ChatOutput{Outcome: Completed}}); d != (FailureDisposition{}) {
		t.Fatal(d)
	}
}

func TestFailureScopeIsolation(t *testing.T) {
	previous := SelectionReceipt{CredentialRevision: "old", Binding: CallBinding{Route: SelectionRoute{Provider: "openai", Group: "shared", Account: "a", Model: "fixed"}}}
	alias := SelectionRoute{Provider: "openai", Group: "shared", Account: "b", Model: "fixed"}
	if !failureScopeMatches("group", previous, alias, "other") || !failureScopeMatches("provider", previous, alias, "other") {
		t.Fatal("alias bypass")
	}
	alias.Group = "independent"
	if failureScopeMatches("group", previous, alias, "other") {
		t.Fatal("independent group blocked")
	}
	if failureScopeMatches("credential", previous, previous.Binding.Route, "new") || !failureScopeMatches("credential", previous, previous.Binding.Route, "old") {
		t.Fatal("credential revision lost")
	}
}

func TestFailureFencesFreshSelectionAfterReopen(t *testing.T) {
	for _, outcome := range []ChatOutcome{RateLimited, AuthenticationFailed, InvalidRequest, ProviderFailure, EffectUnknown, ProtocolUnknown} {
		t.Run(string(outcome), func(t *testing.T) {
			ctx := context.Background()
			path := filepath.Join(t.TempDir(), "failure.sqlite")
			db, s := openJournal(t, path)
			c, port := selectionFixture(t, s, false)
			first, _, err := s.SelectCall(ctx, c, port)
			if err != nil {
				t.Fatal(err)
			}
			input := ChatInput{Model: first.Binding.Route.Model, Messages: []ChatMessage{{Role: "user", Content: "test"}}, MaxOutputTokens: 32}
			body, _ := EncodeChat(input)
			_, evidence, err := s.beginDispatch(ctx, DispatchCommand{Lane: c.Lane, Run: c.Run, Selection: first.ID, Input: input}, body)
			if err != nil {
				t.Fatal(err)
			}
			evidence.Output.Outcome = outcome
			if err = s.saveDispatch(ctx, evidence); err != nil {
				t.Fatal(err)
			}
			db.Close()
			_, s = openJournal(t, path)
			calls := 0
			reserve := port.Reserve
			port.Reserve = func(ctx context.Context, b CallBinding) (ReservationResult, error) { calls++; return reserve(ctx, b) }
			c.Invocation, c.Dispatch = "replacement", "replacement"
			if _, _, err = s.SelectCall(ctx, c, port); err == nil || calls != 0 {
				t.Fatalf("blind replacement: err=%v calls=%d", err, calls)
			}
			authorized := 0
			port.AuthorizeFailure = func(_ context.Context, a FailureAdmission) error {
				authorized++
				if a.Previous.Dispatch != evidence.Dispatch || !a.Disposition.ReconciliationRequired || a.Candidate.Model != input.Model {
					t.Fatalf("lost failure or route: %+v", a)
				}
				return nil // Fixture stands for trusted reconciliation + Flow retry approval.
			}
			if _, _, err = s.SelectCall(ctx, c, port); err != nil || calls != 1 || authorized == 0 {
				t.Fatalf("approved replacement: err=%v calls=%d approval=%d", err, calls, authorized)
			}
		})
	}
}
