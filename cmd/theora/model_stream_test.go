package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

const modelFragment = "data: {\"type\":\"response.output_text.delta\",\"output_index\":0,\"item_id\":\"same-id\",\"delta\":\"preview\"}\n\n"

func TestStreamAttemptChanges(t *testing.T) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimSuffix(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), "-access")
		calls = append(calls, key)
		fmt.Fprint(w, modelFragment)
		if strings.HasPrefix(key, "codex") {
			sendFailed(w, "invalid_model", "rejected")
			return
		}
		sendCompleted(w)
	}))
	defer srv.Close()
	p := newChainProvider(t, srv.URL)
	req := chainRequest()
	var events []codex.StreamEvent
	req.Observer = func(event codex.StreamEvent) error {
		events = append(events, event)
		return nil
	}
	got, err := p.Complete(context.Background(), req)
	if err != nil || got.Provider != "xai" || got.Model != "second" || got.Account != "xai" || len(got.Tried) != 2 {
		t.Fatalf("response %+v error %v", got, err)
	}
	if !reflect.DeepEqual(calls, []string{"codex", "codex-2", "xai"}) || len(events) != 8 {
		t.Fatalf("calls %v events %+v", calls, events)
	}
	checkAttemptTargets(t, events)
}

func checkAttemptTargets(t *testing.T, events []codex.StreamEvent) {
	for i, target := range []codex.TargetAccount{
		{Provider: "codex", Model: "first", Account: "codex"},
		{Provider: "codex", Model: "first", Account: "codex-2"},
		{Provider: "xai", Model: "second", Account: "xai"},
	} {
		start := i * 3
		if events[start].Op != "begin" || events[start+1].Op != "append" || events[start+1].ItemID != "same-id" {
			t.Fatal(events)
		}
		count := 3
		if i == 2 {
			count = 2
		} else if events[start+2].Op != "invalidate" {
			t.Fatal(events)
		}
		for _, event := range events[start : start+count] {
			if event.Target != target {
				t.Fatalf("target %+v want %+v", event.Target, target)
			}
		}
	}
}

func TestStreamObserverFailure(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		// A complete executable tool is already decoded before the sink fails.
		fmt.Fprint(w, "event: response.output_item.done\ndata: {\"item\":{\"type\":\"function_call\",\"call_id\":\"write\",\"name\":\"write_file\",\"arguments\":\"{\\\"path\\\":\\\"must-not-exist\\\",\\\"content\\\":\\\"bad\\\"}\"}}\n\n")
		fmt.Fprint(w, modelFragment)
		sendCompleted(w)
	}))
	defer srv.Close()
	p := newChainProvider(t, srv.URL)
	cause := &codex.ErrProviderRejected{Status: 403, Body: "local sink error"}
	notes := 0
	req := chainRequest()
	req.Observer = func(event codex.StreamEvent) error {
		if event.Op == "append" {
			notes++
			return cause
		}
		return nil
	}
	got, err := p.Complete(context.Background(), req)
	var delivery *codex.ErrStreamObserver
	if !errors.As(err, &delivery) || delivery.Cause != cause || calls != 1 || notes != 1 {
		t.Fatalf("error %v HTTP %d notes %d", err, calls, notes)
	}
	// Even the already complete tool must not reach the caller's executor.
	if !reflect.DeepEqual(got, codex.Response{}) {
		t.Fatalf("local delivery failure returned executable items: %+v", got)
	}
	if p.state.Accounts["codex"].State == "rejected" {
		t.Fatal("local observer failure rejected the account")
	}
}
