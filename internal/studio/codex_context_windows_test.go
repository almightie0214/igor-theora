package studio

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestCodexEstimatedContextProtectedResume(t *testing.T) {
	s, c, _ := productionRouteFixture(t, strings.Repeat("retireable", 30000))
	ctx := context.Background()
	v, err := s.ContextView(ctx, c.Lane, c.Run, c.ContextView)
	if err != nil || v.State != "parked" || v.Reason != string(ContextCapacityExceeded) {
		t.Fatal("large context did not park", err)
	}
	// Recreate the portable candidate, not the already projected protected prefix.
	r := c.Request
	r.Instructions = nil
	r.Content = r.Content[len(r.Content)-1:]
	command := InvocationContextCommand{Lane: c.Lane, Run: c.Run, Previous: v.ID, Checkpoint: "checkpoint", RemainingWork: "work", Request: r}
	if _, err = s.ComposeInvocationContext(ctx, command); !errors.Is(err, ErrContextUnchanged) {
		t.Fatal("unchanged resume", err)
	}
	command.Request.Content = append([]InvocationContent(nil), r.Content...)
	command.Request.Content[0].Text = "short"
	next, err := s.ComposeInvocationContext(ctx, command)
	if err != nil || next.State != "ready" {
		t.Fatal("smaller supported context unavailable", err)
	}
	if !reflect.DeepEqual(next.Invocation.Instructions, v.Invocation.Instructions) || len(next.Invocation.Content) != len(v.Invocation.Content) {
		t.Fatal("protected authority/objectives lost")
	}
	command.Previous = next.ID
	command.Request.Scope.Principal = "foreign"
	if _, err = s.ComposeInvocationContext(ctx, command); err == nil {
		t.Fatal("foreign principal context")
	}
}

func TestCodexAgentLoopUsesExactProtectedRequest(t *testing.T) {
	s, c, reserve := productionRouteFixture(t)
	ctx := context.Background()
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.Write([]byte(codecStream()))
		} else {
			w.Write([]byte(nativeFinalStream()))
		}
	}))
	defer server.Close()
	e := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	e.transport.endpoint = server.URL
	var mappings []NativeCallMapping
	dispatch := func(ctx context.Context, input InvocationRequest) (string, error) {
		selected, _, err := s.SelectCall(ctx, SelectionCommand{Lane: c.Lane, Run: c.Run, Invocation: input.ID, Dispatch: input.ID + "-http"}, reserve)
		if err != nil {
			return "", err
		}
		command := c
		command.Selection = selected.ID
		command.Request = input
		command.Mappings = mappings
		out, err := e.Dispatch(ctx, command)
		if out.OAuth != nil {
			mappings = append(mappings, out.OAuth.Mappings...)
		}
		return out.Dispatch, err
	}
	a := NewAgentExecutor(s, ReservationPort{})
	result, err := a.ExecutePreparedRun(ctx, LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "production-test", WindowSteps: 2}}, c.Request, dispatch)
	if err != nil || result.Outcome != "completed" || calls != 2 {
		t.Fatalf("exact protected native loop: %s calls=%d err=%v", result.Outcome, calls, err)
	}
	var unused int
	if err = s.db.QueryRow(`SELECT count(*) FROM studio_selections s LEFT JOIN studio_http_intents i ON i.selection=s.id WHERE s.run_id=? AND i.dispatch IS NULL`, c.Run).Scan(&unused); err != nil || unused != 0 {
		t.Fatal("unused bootstrap reservation", unused, err)
	}
}
