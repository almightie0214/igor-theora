package studio

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestM10T06CheckpointSuccessors(t *testing.T) {
	for _, work := range []bool{false, true} {
		t.Run(fmt.Sprintf("new-work-%t", work), func(t *testing.T) {
			s, c := nativeHTTPFixture(t)
			c = nativeBudgetRun(t, s, c, 1, "")
			count := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				count++
				fmt.Fprint(w, codecStream())
			}))
			defer server.Close()
			ctx := context.Background()
			command := LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "checkpoint", WindowSteps: 2}}
			execute := func(store *Store, input CodexDispatchCommand) LoopResult {
				t.Helper()
				command.Run = input.Run
				r, err := NewAgentExecutor(store, ReservationPort{}).ExecuteNative(ctx, command, input.Request,
					nativeBudgetDispatch(store, input, server.URL, func(context.Context, ReservationResult, DispatchEvidence) error { return nil }))
				if err != nil || r.Outcome != "budget_exhausted" || r.Budget.Reason != "step_limit" || !r.Budget.Resumable {
					t.Fatalf("terminal: %+v %v", r, err)
				}
				return r
			}
			a := execute(s, c)
			var b CodexDispatchCommand
			if work {
				b = nativeBudgetRun(t, s, c, 2, c.Run)
			} else {
				// A distinct successor keeps the exhausted allowance: no new approval
				// or model dispatch is needed to persist its controlled terminal.
				b = m10T06UnchangedAllowance(t, s, c)
			}
			result := execute(s, b)
			want, origin := a.Progress, c.Run
			wantCount := 1
			if work {
				want, origin = result.Progress, b.Run
				wantCount = 2
			} else {
				assertM10T06ZeroStep(t, s, result)
			}
			if count != wantCount || want.Step != 1 || result.Budget.Checkpoint != want || result.Budget.CheckpointRun != origin {
				t.Fatalf("checkpoint lost: %+v want %+v from %s; dispatches=%d", result.Budget, want, origin, count)
			}
			reopened, err := OpenStore(ctx, s.db)
			if err != nil {
				t.Fatal(err)
			}
			if replay := execute(reopened, b); !reflect.DeepEqual(result, replay) || count != wantCount {
				t.Fatal("reopen changed terminal or dispatched again")
			}
			next := nativeBudgetRun(t, reopened, b, 3, b.Run)
			command.Run = next.Run
			inherited, fresh, err := reopened.beginLoop(ctx, command)
			if err != nil || !fresh {
				t.Fatalf("approved successor: %v", err)
			}
			if inherited.Budget.Checkpoint != want || inherited.Budget.CheckpointRun != origin {
				t.Fatalf("successor lost originating checkpoint: %+v", inherited.Budget)
			}
		})
	}
}

func assertM10T06ZeroStep(t *testing.T, s *Store, result LoopResult) {
	t.Helper()
	var rows int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_progress WHERE run_id=?`, result.Run).Scan(&rows); err != nil || rows != 0 || result.Progress.Step != 0 || len(result.Dispatches) != 0 {
		t.Fatalf("zero-step successor did work: %+v rows=%d err=%v", result, rows, err)
	}
}

func m10T06UnchangedAllowance(t *testing.T, s *Store, c CodexDispatchCommand) CodexDispatchCommand {
	t.Helper()
	ctx := context.Background()
	m, err := s.Manifest(ctx, c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	a := m.Admission
	a.Origin.NodeRun.RunID = "zero-step-successor"
	a.Budget.PreviousRun = c.Run
	crew, err := CaptureCrewMaterial(a.Crew, sha256.Sum256(a.Crew))
	if err != nil {
		t.Fatal(err)
	}
	next, err := s.Admit(ctx, AdmissionCommand{Lane: c.Lane, Origin: a.Origin, Crew: crew, Execution: a.Execution, ContextView: a.ContextView, Budget: a.Budget})
	if err != nil {
		t.Fatal(err)
	}
	c.Run = next.ID
	r := c.Request
	r.ID = fmt.Sprintf("%s-inv-1", c.Run)
	r.Instructions = nil
	r.Content = r.Content[len(r.Content)-1:]
	v, err := s.ComposeInvocationContext(ctx, InvocationContextCommand{Lane: c.Lane, Run: c.Run, Checkpoint: "checkpoint", RemainingWork: "work", Request: r})
	if err != nil {
		t.Fatal(err)
	}
	c.Request, c.ContextView = *v.Invocation, v.ID
	return c
}
