package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestAuthPauseWatchesListProviders(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.deps.Roles.Implementer.Fallback = []codex.Target{{Provider: "xai", Model: "fallback", Effort: "low"}}
	e := New(f.deps)
	stamp := f.clock.Now()
	setAuthFileTime(t, f.dir, "codex", stamp)
	setAuthFileTime(t, f.dir, "xai", stamp)
	e.stopForAuth("g1/t1", 1, "implement", "codex", &codex.ErrProviderRejected{})
	if e.canStart() {
		t.Fatal("auth pause not set")
	}
	setAuthFileTime(t, f.dir, "claude", stamp.Add(time.Hour))
	if e.canStart() {
		t.Fatal("unlisted provider lifted pause")
	}
	path := filepath.Join(f.dir, ".theora", "config", "xai-auth.json")
	if err := os.Chtimes(path, stamp.Add(time.Minute), stamp.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if !e.canStart() {
		t.Fatal("second provider change did not lift pause")
	}
}

func TestE2EPriorTargetFixRound(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.setGate(childArgs("content", "t1.txt", "corrected\n"))
	f.deps.Limits.MaxTotalTokens = 20
	f.deps.Roles.Implementer.Fallback = []codex.Target{{Provider: "xai", Model: "second", Effort: "low"}}
	f.e = New(f.deps)
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if len(req.Fallback) != 1 {
			t.Error("engine lost fallback", req)
		}
		resp := writeSubmit("t1.txt", "broken\n")
		resp.Provider, resp.Model, resp.Account = "codex", "first", "codex"
		resp.Usage = codex.Usage{Input: 10, Output: 3}
		if n > 0 {
			resp = writeSubmit("t1.txt", "corrected\n")
			resp.Provider, resp.Model, resp.Account = "xai", "second", "xai"
			resp.Usage = codex.Usage{Input: 1000, Output: 3}
		}
		return resp, nil
	})
	f.done()
	runs := runsAt(f.runs("t1"), "implement")
	if len(runs) != 2 || runs[1].Status != "succeeded" || runs[1].Round != 2 || runs[1].Usage.Input != 1000 {
		t.Fatal(runs)
	}
}

func TestRestartRetainsModelSwitchBudget(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	_, a := seedRestartAttempt(t, f)
	first := codex.Response{Provider: "codex", Model: "first", Account: "codex", Status: "completed", Usage: codex.Usage{Input: 10, Output: 3}, Items: []codex.Item{{Kind: "message", Role: "assistant", Text: "working"}}}
	appendRestartEvent(t, f, a.runID, agent.ModelResponse, first, f.clock.Now())
	packet := f.e.agentSpec(f.ctx, a, "implementer").Packet
	items := append([]codex.Item{{Kind: "message", Role: "user", Text: packet}}, first.Items...)
	appendRestartEvent(t, f, a.runID, agent.ModelRequest, codex.Request{Items: items}, f.clock.Now())
	second := first
	second.Model = "second"
	second.Usage.Input = 1000
	appendRestartEvent(t, f, a.runID, agent.ModelResponse, second, f.clock.Now())
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	next := f.e.continued[taskKey{"g1", "t1"}]
	if next == nil {
		t.Fatal("attempt was not continued", f.log.String())
	}
	spec := f.e.agentSpec(f.ctx, next, "implementer")
	if spec.PriorTarget != second.Target() || spec.Limits.MaxTotalTokens != f.deps.Limits.MaxTotalTokens-16 {
		t.Fatal(spec.PriorTarget, spec.Limits)
	}
}

func TestPriorTargetSwitchSkipsInputAcrossRuns(t *testing.T) {
	t.Parallel()
	prior := codex.TargetAccount{Provider: "codex", Model: "first", Account: "codex"}
	second := codex.Response{Provider: "codex", Model: "second", Account: "codex", Usage: codex.Usage{Input: 1000, CachedInput: 20, Output: 5}}
	third := second
	third.Usage = codex.Usage{Input: 100, CachedInput: 20, Output: 5}
	responseEvent := func(resp codex.Response) store.Event {
		data, err := json.Marshal(resp)
		if err != nil {
			t.Fatal(err)
		}
		return store.Event{Kind: agent.ModelResponse, Payload: string(data)}
	}
	target := prior
	spent, _, err := implementSpent(store.Run{}, []store.Event{responseEvent(second)}, false, &target)
	if err != nil || spent != 5 || target != second.Target() {
		t.Fatal(spent, target, err)
	}
	spent, _, err = implementSpent(store.Run{}, []store.Event{responseEvent(third)}, false, &target)
	if err != nil || spent != 85 {
		t.Fatal(spent, err)
	}
	deps := newPacketDeps(t, oneTask())
	task, err := deps.Store.Task(context.Background(), graph.TaskRef{GoalID: "g1", ID: "t1"})
	if err != nil {
		t.Fatal(err)
	}
	a := &attemptState{task: task, round: 2, conversation: &agent.Conversation{}, priorTarget: second.Target()}
	spec := New(deps).agentSpec(context.Background(), a, "implementer")
	if spec.Continued || spec.PriorTarget != second.Target() || spec.Prior != a.conversation {
		t.Fatal(spec)
	}
	// The same metadata is taken from the last model_response on restart.
	if got := lastResponseTarget([]store.Event{responseEvent(second), responseEvent(third)}, prior); got != third.Target() {
		t.Fatal(got)
	}
	old := second
	old.Model = ""
	target = prior
	spent, _, err = implementSpent(store.Run{}, []store.Event{responseEvent(old)}, false, &target)
	if err != nil || spent != 985 {
		t.Fatal("old events must count input", spent, err)
	}
}
