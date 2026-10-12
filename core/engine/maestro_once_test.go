package engine

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestMaestroOnceRecordsEngineFailure(t *testing.T) {
	t.Parallel()
	for _, action := range []string{"restart", "escalate", "reply", "answer", "retry", "close_goal"} {
		t.Run(action, func(t *testing.T) {
			t.Parallel()
			testOnceDecision(t, action)
		})
	}
}

func testOnceDecision(t *testing.T, action string) {
	f := newGitFixture(t, []graph.Task{{ID: "t1"}, {ID: "t2"}}, nil)
	blockForMaestro(f, "t1")
	open, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t2", Stage: "implement", Attempt: 1, Round: 1, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	args := map[string]any{}
	if action == "reply" || action == "answer" {
		args["text"] = "Use text"
	}
	if action == "escalate" || action == "close_goal" {
		args["reason"] = "Operator decision"
	}
	trigger := Trigger{Task: graph.TaskRef{GoalID: "g1", ID: "t1"}, Stderr: "discard-prefix" + strings.Repeat("x", 64*1024-9) + "fatal end", Exits: []int{1, 2, 1}}
	var packet string
	f.provider.set("t1/maestro", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		packet = req.Items[0].Text
		requireText(t, packet, "# Goal", "# History", "# Engine failure", "fatal end", "# Usage", "# Finish")
		if strings.Contains(packet, "# Last failure") || strings.Contains(packet, "discard-prefix") {
			t.Error("wrong failure section")
		}
		return response(toolCall(action, args)), nil
	})
	err = MaestroOnce(f.ctx, f.deps, trigger)
	checkOnceDecision(t, err, action)
	if state := readState(t, f); state.LastRestart != nil {
		t.Fatalf("successful decision recorded as failure: %+v", state)
	}
	checkOnceEvidence(t, f, trigger, packet, open, action)
	if openRuns, err := f.db.OpenRuns(f.ctx, graph.TaskRef{GoalID: "g1", ID: "t2"}); err != nil || len(openRuns) != 1 {
		t.Fatal("child evidence was interrupted", err)
	}
}

func checkOnceDecision(t *testing.T, err error, action string) {
	var decision *ErrMaestroResult
	if !errors.As(err, &decision) || decision.Action != action {
		t.Fatalf("decision: %v", err)
	}
	if (action == "reply" || action == "answer") && decision.Text != "Use text" {
		t.Fatal(decision)
	}
	if (action == "escalate" || action == "close_goal") && decision.Reason != "Operator decision" {
		t.Fatal(decision)
	}
}

func checkOnceEvidence(t *testing.T, f *fixture, trigger Trigger, packet string, open int64, action string) {
	runs := runsAt(f.runs("t1"), "maestro")
	if len(runs) != 1 || runs[0].Status != "succeeded" || !strings.Contains(runs[0].Result, `"action":"`+action+`"`) {
		t.Fatalf("runs: %+v", runs)
	}
	events, err := f.db.Events(f.ctx, runs[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	var note struct {
		EngineFailure engineFailure `json:"engine_failure"`
	}
	if len(events) == 0 || events[0].Kind != "note" || json.Unmarshal([]byte(events[0].Payload), &note) != nil {
		t.Fatalf("note: %+v", events)
	}
	evidence := note.EngineFailure
	if len(evidence.Stderr) != 64*1024 || !reflect.DeepEqual(evidence.Exits, trigger.Exits) || len(evidence.OpenRuns) != 1 || evidence.OpenRuns[0].ID != open {
		t.Fatalf("evidence: %+v", evidence)
	}
	data, _ := json.MarshalIndent(evidence, "", "  ")
	if !strings.Contains(packet, string(data)) {
		t.Fatal("packet and note evidence differ")
	}
	if _, err := os.Stat(runs[0].Worktree); !os.IsNotExist(err) {
		t.Fatalf("checkout not cleaned: %v", err)
	}
}

func TestMaestroOnceFailureIsNotDecision(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.provider.set("t1/maestro", func(context.Context, codex.Request, int) (codex.Response, error) {
		return codex.Response{}, codex.ErrProviderUnavailable
	})
	err := MaestroOnce(f.ctx, f.deps, Trigger{Task: graph.TaskRef{GoalID: "g1", ID: "t1"}})
	var decision *ErrMaestroResult
	if err == nil || errors.As(err, &decision) {
		t.Fatalf("failure became a decision: %v", err)
	}
	runs := runsAt(f.runs("t1"), "maestro")
	if len(runs) != 1 || runs[0].Failure != graph.ProviderUnavailable {
		t.Fatalf("runs: %+v", runs)
	}
	state := readState(t, f)
	if !strings.Contains(state.LastRestart.Reason, "MaestroOnce failed (provider_unavailable)") || !state.LastRestart.At.Equal(f.clock.Now()) {
		t.Fatalf("missing failure observation: %+v", state)
	}
	if state.AuthPaused != nil || state.PushFailed != nil {
		t.Fatalf("outage mislabeled as auth or push failure: %+v", state)
	}
	err = MaestroOnce(f.ctx, f.deps, Trigger{Task: graph.TaskRef{GoalID: "g1", ID: "absent"}})
	if err == nil || len(runsAt(f.runs("t1"), "maestro")) != 1 {
		t.Fatal("invalid Task accepted")
	}
}

func TestMaestroOnceRejectedProviderRecordsReason(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.provider.set("t1/maestro", func(context.Context, codex.Request, int) (codex.Response, error) {
		return codex.Response{}, &codex.ErrProviderRejected{Status: 401, Body: "Login required"}
	})
	err := MaestroOnce(f.ctx, f.deps, Trigger{Task: graph.TaskRef{GoalID: "g1", ID: "t1"}})
	var decision *ErrMaestroResult
	if err == nil || errors.As(err, &decision) {
		t.Fatalf("rejection became a decision: %v", err)
	}
	state := readState(t, f)
	if !strings.Contains(state.LastRestart.Reason, "MaestroOnce failed (provider_rejected)") || !state.LastRestart.At.Equal(f.clock.Now()) {
		t.Fatalf("missing failure observation: %+v", state)
	}
	if state.AuthPaused == nil || state.AuthPaused.Provider != "codex" {
		t.Fatalf("failure observation lost auth pause: %+v", state)
	}
}

func TestEngineStderrTailDoesNotSplitUTF8(t *testing.T) {
	t.Parallel()
	text := strings.Repeat("가", 30000) + "end"
	tail := stderrTail(text)
	if len(tail) > 64*1024 || !strings.HasSuffix(tail, "end") || !utf8.ValidString(tail) {
		t.Fatal("invalid tail")
	}
}
