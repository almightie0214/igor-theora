package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestDesignStream(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	turns := []store.DesignTurn{queueDesign(t, f, 0, "first"), queueDesign(t, f, 0, "second")}
	entered, release := make(chan struct{}, 2), make(chan struct{})
	f.provider.set("/designer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
		text := req.CacheKey
		for _, e := range []codex.StreamEvent{
			{Op: "begin", Target: codex.TargetAccount{Provider: "codex", Model: "designer"}},
			{Op: "append", Kind: "arguments", Name: "reply", Item: 0, ItemID: "same", Text: `{"text":"` + text},
		} {
			if req.Observer == nil {
				return codex.Response{}, fmt.Errorf("missing observer")
			}
			if err := req.Observer(e); err != nil {
				return codex.Response{}, err
			}
		}
		entered <- struct{}{}
		select {
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		case <-release:
		}
		return response(toolCall("reply", map[string]any{"text": "final " + text})), nil
	})
	f.tick()
	awaitSignal(t, entered)
	awaitSignal(t, entered)
	for _, turn := range turns {
		row := readDesignTurn(t, f, turn)
		if row.Answer != "" || row.RunID == 0 {
			t.Fatal(row)
		}
		events, err := f.db.Events(f.ctx, row.RunID)
		if err != nil {
			t.Fatal(err)
		}
		checkDesignStreamEvents(t, events, fmt.Sprintf("design-chat:%d", turn.ChatID), false)
	}
	close(release)
	for _, turn := range turns {
		finishDesignerChat(t, f, turn.ChatID)
		row := readDesignTurn(t, f, turn)
		text := fmt.Sprintf("design-chat:%d", turn.ChatID)
		if row.Answer != "final "+text {
			t.Fatal(row)
		}
		events, err := f.db.Events(f.ctx, row.RunID)
		if err != nil {
			t.Fatal(err)
		}
		checkDesignStreamEvents(t, events, text, true)
		conversation, ok, err := conversationFromEvents(events)
		if err != nil || !ok || conversation == nil {
			t.Fatalf("%v %v", ok, err)
		}
		for _, item := range conversation.Items {
			if item.Text == text || strings.Contains(item.Text, "design_stream") {
				t.Fatal("preview entered context", item)
			}
		}
	}
}

func checkDesignStreamContext(t *testing.T, events []store.Event) {
	var modelEvents []store.Event
	for _, e := range events {
		if e.Kind != agent.Note {
			modelEvents = append(modelEvents, e)
		}
	}
	got, ok, err := conversationFromEvents(events)
	if err != nil || !ok {
		t.Fatalf("stream conversation=%v ok=%t err=%v", got, ok, err)
	}
	want, ok, err := conversationFromEvents(modelEvents)
	if err != nil || !ok || !reflect.DeepEqual(got, want) {
		t.Fatalf("notes changed stored conversation: got=%v want=%v err=%v", got, want, err)
	}
}

func checkDesignStreamIdentity(t *testing.T, request, attempt, item int, kind string) {
	if request != 1 || attempt != 1 || item != 0 || kind != "reply" {
		t.Fatalf("identity=%d/%d/%d/%s", request, attempt, item, kind)
	}
}

func TestDesignStreamSink(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	turn := queueDesign(t, f, 0, "sink")
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	task, err := f.db.Task(f.ctx, designRef())
	if err != nil {
		t.Fatal(err)
	}
	a := &attemptState{task: task, runID: id, stage: "design"}
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	spec, err := f.e.designSpec(ctx, a, turn, "packet")
	if err != nil {
		t.Fatal(err)
	}
	var writeErr error
	sink := spec.Sink
	spec.Sink = func(kind string, data json.RawMessage) error {
		err := sink(kind, data)
		if err != nil {
			writeErr = err
		}
		return err
	}
	spec.Provider = designStreamProviderFunc(func(_ context.Context, req codex.Request) (codex.Response, error) {
		for _, e := range []codex.StreamEvent{{Op: "begin"}, {Op: "append", Kind: "arguments", Name: "reply", Text: `{"text":"pending`}} {
			if err := req.Observer(e); err != nil {
				return codex.Response{}, err
			}
		}
		cancel()
		a.runID = 0 // force a real FK write failure for the reset, not cancellation
		err := req.Observer(codex.StreamEvent{Op: "invalidate"})
		return codex.Response{}, &codex.ErrStreamObserver{Cause: err}
	})
	_, err = agent.Run(ctx, spec)
	if writeErr == nil || errors.Is(writeErr, context.Canceled) || !errors.Is(err, writeErr) || failure(err) != "interrupted" {
		t.Fatalf("run=%v write=%v", err, writeErr)
	}
	// The engine retains this chain at both later cancellation assignments.
	source, err := os.ReadFile("designer.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, cause := range []string{"ctx.Err()", "context.Canceled"} {
		assignment := `err = &agent.RunError{Failure: string(graph.Interrupted), Cause: errors.Join(` + cause + `, err)}`
		if strings.Count(string(source), assignment) != 1 {
			t.Fatal("engine discards cancellation cause", cause)
		}
	}
	t.Run("ordinary cancellation", testDesignStreamSinkContext)
}

type designStreamProviderFunc func(context.Context, codex.Request) (codex.Response, error)

func (fn designStreamProviderFunc) Complete(ctx context.Context, req codex.Request) (codex.Response, error) {
	return fn(ctx, req)
}

func testDesignStreamSinkContext(t *testing.T) {
	f := newDesignFixture(t, nil)
	turn := queueDesign(t, f, 0, "sink context")
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(f.ctx)
	spec, err := f.e.designSpec(ctx, &attemptState{runID: id}, turn, "packet")
	cancel()
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{agent.Note, agent.ModelRequest, agent.ToolCall} {
		if err := spec.Sink(kind, json.RawMessage(`{"message":"ordinary"}`)); !errors.Is(err, context.Canceled) {
			t.Fatalf("kind=%s error=%v", kind, err)
		}
	}
	if err := spec.Sink(agent.Note, json.RawMessage(`{"design_stream":{"request":1,"attempt":1,"item":0,"kind":"reply","op":"reset","text":""}}`)); err != nil {
		t.Fatal(err)
	}
	events, err := f.db.Events(f.ctx, id)
	if err != nil || len(events) != 1 || !strings.Contains(events[0].Payload, `"op":"reset"`) {
		t.Fatalf("events=%v error=%v", events, err)
	}
	f.clock.mu.Lock()
	defer f.clock.mu.Unlock()
	if len(f.clock.deadlines) != 0 {
		t.Fatal("presentation write deadline not released")
	}
}

func TestDesignStreamCancel(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	turn := queueDesign(t, f, 0, "cancel")
	entered := make(chan struct{}, 1)
	f.provider.set("/designer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
		for _, e := range []codex.StreamEvent{{Op: "begin"}, {Op: "append", Kind: "arguments", Name: "reply", Text: `{"text":"pending`}} {
			if err := req.Observer(e); err != nil {
				return codex.Response{}, err
			}
		}
		entered <- struct{}{}
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	f.tick()
	awaitSignal(t, entered)
	f.e.designers[turn.ChatID].cancel()
	finishDesignerChat(t, f, turn.ChatID)
	row := readDesignTurn(t, f, turn)
	events, err := f.db.Events(f.ctx, row.RunID)
	if err != nil {
		t.Fatal(err)
	}
	var reset bool
	for _, e := range events {
		if e.Kind == agent.Note && strings.Contains(e.Payload, `"op":"reset"`) {
			reset = true
		}
	}
	if !reset || row.Answer != "" {
		t.Fatalf("cancel left preview: reset=%t answer=%q events=%+v", reset, row.Answer, events)
	}
}

func checkDesignStreamEvents(t *testing.T, events []store.Event, text string, finished bool) {
	checkDesignStreamContext(t, events)
	var preview string
	var responseSeen, reset bool
	for _, event := range events {
		if event.Kind == agent.ModelResponse {
			responseSeen = true
		}
		if event.Kind != agent.Note {
			continue
		}
		var n struct {
			Stream *struct {
				Request, Attempt, Item int
				Kind, Op, Text         string
			} `json:"design_stream"`
		}
		if err := json.Unmarshal([]byte(event.Payload), &n); err != nil {
			t.Fatal(err)
		}
		if n.Stream == nil {
			continue
		}
		s := n.Stream
		checkDesignStreamIdentity(t, s.Request, s.Attempt, s.Item, s.Kind)
		switch s.Op {
		case "append":
			if responseSeen {
				t.Fatal("preview first appeared after terminal")
			}
			preview += s.Text
		case "reset":
			reset = true
		}
	}
	if preview != text || reset != finished || responseSeen != finished {
		t.Fatalf("preview=%q want=%q reset=%t terminal=%t finished=%t", preview, text, reset, responseSeen, finished)
	}
}
