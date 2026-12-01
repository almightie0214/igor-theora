package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

func hostChatWake(t *testing.T) {
	h, model := newHostFixture(t)
	parent := contractContext(t)
	ctx, cancel := context.WithCancel(parent)
	entry := hostEntry(t, "standby")
	hostRegistry(t, entry)
	s, err := store.Open(filepath.Join(entry.Path, ".theora", "data", "core.sqlite3"))
	designOK(t, err)
	defer s.Close()
	input := store.DesignTurnInput{Text: "initial", Model: `{"provider":"codex","model":"fixture","context_tokens":200000}`}
	_, _, err = s.AddDesignTurn(ctx, 0, input, time.Now())
	designOK(t, err)
	port, _, err := openExecutionPort(ctx, filepath.Dir(h.home), []string{"127.0.0.1:0"})
	designOK(t, err)
	done := make(chan error, 1)
	go func() { done <- serveHost(ctx, h, port) }()
	defer func() {
		cancel()
		model.stop()
		if err := awaitSignal(t, done); err != nil {
			t.Error(err)
		}
	}()
	hostCall(t, model.calls)
	input.Text = "arrived while another chat is running"
	chat, turn, err := s.AddDesignTurn(ctx, 0, input, time.Now())
	designOK(t, err)
	connectProjectWake("", port.listener.Addr().String())
	req := hostCall(t, model.calls)
	if !strings.HasSuffix(req.CacheKey, fmt.Sprintf("design-chat:%d", chat)) || len(req.Items) == 0 || !strings.Contains(req.Items[0].Text, input.Text) {
		t.Fatal("new conversation did not reach provider", req.CacheKey, req.Items)
	}
	designOK(t, s.StopDesignTurn(ctx, chat, turn, time.Now()))
	connectProjectWake("", port.listener.Addr().String())
	select {
	case run := <-model.cancelled:
		if run != req.RunID {
			t.Fatal("stop reached the wrong provider request", run, req.RunID)
		}
	case <-parent.Done():
		t.Fatal("chat stop did not reach its provider")
	}
	select {
	case err := <-done:
		done <- err
		t.Fatal("host ended while another chat was running", err)
	default:
	}
}
