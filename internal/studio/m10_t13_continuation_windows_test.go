package studio

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestM10T13InheritedWorkReachesCodexWire(t *testing.T) {
	for _, work := range []bool{false, true} {
		t.Run(fmt.Sprintf("successor-work-%t", work), func(t *testing.T) { testM10T13CodexCheckpointChain(t, work) })
	}
}

func testM10T13CodexCheckpointChain(t *testing.T, work bool) {
	s, first, port := configuredProductionRoute(t, false, func(a *AdmissionCommand, _ *admittedRoute) {
		a.Budget.MaxSteps = &BudgetLimit{Value: 1, Source: "fixture", Principal: "operator", Reason: "approved test allowance"}
		a.Origin.NodeRun.BudgetReference = "approval-a"
		a.Origin.NodeRun.RemainingWork = "finish the inherited work"
	})
	steps, approval := uint64(1), "approval-a"
	if work {
		steps, approval = 2, "approval-b"
	}
	var requests []guidanceWire
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var wire guidanceWire
		if err := json.NewDecoder(r.Body).Decode(&wire); err != nil {
			t.Error(err)
		}
		requests = append(requests, wire)
		if uint64(len(requests)) == steps+1 {
			fmt.Fprint(w, nativeFinalStream())
		} else {
			fmt.Fprint(w, codecStream())
		}
	}))
	defer server.Close()
	executor := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	executor.transport.endpoint = server.URL
	agent := NewAgentExecutor(s, port)
	c := LoopCommand{Lane: first.Lane, Run: first.Run, Progress: ProgressPolicy{Revision: "checkpoint-wire", WindowSteps: 2}}
	a, err := agent.ExecuteCodex(context.Background(), c, executor)
	if err != nil || a.Outcome != "budget_exhausted" {
		t.Fatal("first work run", a.Outcome, err)
	}
	c = admitM10T13Continuation(t, s, c, a, steps, approval)
	b, err := agent.ExecuteCodex(context.Background(), c, executor)
	if err != nil || b.Outcome != "budget_exhausted" || uint64(len(requests)) != steps {
		t.Fatal("intermediate successor", b.Outcome, len(requests), err)
	}
	origin := a.Run
	if work {
		origin = b.Run
	}
	if b.Budget.CheckpointRun != origin || (b.Progress.Step != 0) != work {
		t.Fatal("incorrect work lineage before final successor")
	}
	s = reopenM10ParkStore(t, s)
	executor.store = s
	c = admitM10T13Continuation(t, s, c, b, steps+1, "approval-c")
	completed, err := NewAgentExecutor(s, port).ExecuteCodex(context.Background(), c, executor)
	if err != nil || completed.Outcome != "completed" {
		t.Fatal("final successor", completed.Outcome, err)
	}
	assertM10T13ContinuationWire(t, requests[len(requests)-1], origin, b.Budget.Checkpoint, b.Budget.RemainingWork)
	if completed.Budget.Steps != steps+1 || uint64(len(completed.Budget.InvocationMeters)) != steps+1 {
		t.Fatal("successor reset cumulative consumption")
	}
}

func admitM10T13Continuation(t *testing.T, s *Store, c LoopCommand, previous LoopResult, steps uint64, approval string) LoopCommand {
	t.Helper()
	ctx := context.Background()
	m, err := s.Manifest(ctx, c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	a := m.Admission
	a.Origin.NodeRun.RunID += "-successor"
	a.Origin.NodeRun.BudgetReference = approval
	a.Origin.NodeRun.Checkpoint, err = json.Marshal(previous.Budget.Checkpoint)
	if err != nil {
		t.Fatal(err)
	}
	a.Origin.NodeRun.RemainingWork = previous.Budget.RemainingWork
	a.Budget.PreviousRun = previous.Run
	a.Budget.MaxSteps = &BudgetLimit{Value: steps, Source: "fixture", Principal: "operator", Reason: "approved test allowance"}
	crew, err := CaptureCrewMaterial(a.Crew, a.CrewDigest)
	if err != nil {
		t.Fatal(err)
	}
	m, err = s.Admit(ctx, AdmissionCommand{Lane: c.Lane, Origin: a.Origin, Crew: crew, Execution: a.Execution, ContextView: a.ContextView, Budget: a.Budget})
	if err != nil {
		t.Fatal(err)
	}
	c.Run = m.ID
	return c
}

func assertM10T13ContinuationWire(t *testing.T, wire guidanceWire, origin AgentRunID, checkpoint ProgressCheckpoint, remaining string) {
	t.Helper()
	for _, item := range wire.Input {
		for _, content := range item.Content {
			var envelope struct{ Checkpoint, RemainingWork string }
			if json.Unmarshal([]byte(content.Text), &envelope) != nil || envelope.Checkpoint == "" {
				continue
			}
			var work struct {
				Run      AgentRunID
				Progress ProgressCheckpoint
			}
			if json.Unmarshal([]byte(envelope.Checkpoint), &work) != nil {
				continue
			}
			if item.Role == "user" && work.Run == origin && work.Progress == checkpoint && envelope.RemainingWork == remaining {
				return
			}
		}
	}
	t.Fatalf("encoded user continuation lost checkpoint or origin %s", origin)
}
