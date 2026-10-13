package agent

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestRunImagesWithSink(t *testing.T) {
	t.Parallel()
	first := response(call("list_dir", `{"path":"."}`))
	first.Provider, first.Model, first.Usage.Input = "codex", "first", 17
	last := response(call("reply", `{"text":"done"}`))
	last.Provider, last.Model, last.Usage.Input = "claude", "last", 31
	s, p := testSpec(t, first, last)
	s.Role = "designer"
	s.ContextTokens = 1000
	s.Limits.MaxInputChars = 1024
	s.Images = []codex.Image{
		{Mime: "image/png", Data: bytes.Repeat([]byte{0, 255}, 32<<10)},
		{Mime: "image/jpeg", Data: []byte{1, 2, 3}},
	}
	events := captureRequestEvents(&s)
	r, err := Run(context.Background(), s)
	if err != nil || r.Kind != "reply" || len(p.requests) != 2 {
		t.Fatalf("kind=%s requests=%d error=%v", r.Kind, len(p.requests), err)
	}
	for n, req := range p.requests {
		if len(req.Items) == 0 {
			t.Fatalf("request %d missing packet", n)
		}
		item := req.Items[0]
		if !reflect.DeepEqual(item, codex.Item{Kind: "message", Role: "user", Text: s.Packet, Images: s.Images}) {
			t.Fatalf("request %d packet lost images", n)
		}
		for _, item := range req.Items[1:] {
			if len(item.Images) != 0 {
				t.Fatalf("request %d attached images outside packet", n)
			}
		}
	}
	assertRequestRecords(t, *events, p.requests)
	if r.Last.Provider != "claude" || r.Last.Model != "last" || r.Last.Input != 31 || r.Usage.Input != 48 {
		t.Fatalf("last=%+v usage=%+v", r.Last, r.Usage)
	}
	if !reflect.DeepEqual(r.Conversation.Items[0].Images, s.Images) {
		t.Fatal("result conversation lost images")
	}
}

func TestRunImagesWithPrior(t *testing.T) {
	t.Parallel()
	for _, priorImages := range [][]codex.Image{nil, {{Mime: "image/png", Data: []byte{0, 255}}}} {
		s, p := testSpec(t, response(call("submit", `{"summary":"done","tests_run":[]}`)))
		s.Prior = &Conversation{Items: []codex.Item{{Kind: "message", Role: "user", Text: "prior", Images: priorImages}}}
		s.Images = []codex.Image{{Mime: "image/jpeg", Data: []byte{1, 2, 3}}}
		s.RoundMessage = "next round"
		events := captureRequestEvents(&s)
		r, err := Run(context.Background(), s)
		if err != nil || len(p.requests) != 1 || r.Kind != "submit" {
			t.Fatalf("kind=%s requests=%d error=%v", r.Kind, len(p.requests), err)
		}
		items := p.requests[0].Items
		if len(items) != 2 || items[0].Text != "prior" || !reflect.DeepEqual(items[0].Images, priorImages) || items[1].Text != s.RoundMessage || len(items[1].Images) != 0 {
			t.Fatalf("continued items=%+v", items)
		}
		assertRequestRecords(t, *events, p.requests)
	}
}

func TestRunLastOnFailedResponse(t *testing.T) {
	t.Parallel()
	s, _ := testSpec(t, codex.Response{Provider: "xai", Model: "failed-model", Status: "failed", Error: "rejected", Usage: codex.Usage{Input: 73}})
	r, err := Run(context.Background(), s)
	var failure *RunError
	if !errors.As(err, &failure) || failure.Failure != "provider_rejected" {
		t.Fatalf("error=%v", err)
	}
	if r.Last.Provider != "xai" || r.Last.Model != "failed-model" || r.Last.Input != 73 {
		t.Fatalf("last=%+v", r.Last)
	}
}

func TestRunLastWithoutResponse(t *testing.T) {
	t.Parallel()
	s, p := testSpec(t)
	p.err = codex.ErrProviderUnavailable
	r, err := Run(context.Background(), s)
	if err == nil || r.Last.Provider != "" || r.Last.Model != "" || r.Last.Input != 0 {
		t.Fatalf("last=%+v error=%v", r.Last, err)
	}
}
