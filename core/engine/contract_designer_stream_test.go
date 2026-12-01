package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
)

func caseDesignStream(t *testing.T) { synctest.Test(t, bubblecaseDesignStream) }

func bubblecaseDesignStream(t *testing.T) {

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
	awaitSignal(t, f.waitCtx, entered)
	awaitSignal(t, f.waitCtx, entered)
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

func caseDesignStreamCancel(t *testing.T) { synctest.Test(t, bubblecaseDesignStreamCancel) }

func bubblecaseDesignStreamCancel(t *testing.T) {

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
	awaitSignal(t, f.waitCtx, entered)
	f.e.chat.designers[turn.ChatID].cancel()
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
