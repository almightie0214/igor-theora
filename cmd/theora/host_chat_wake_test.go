package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/store"
)

type hostChatSwitchGit struct {
	hostGit
	hostCtx context.Context
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (g *hostChatSwitchGit) CommitExists(context.Context, string) (bool, error) {
	return true, nil
}

func (g *hostChatSwitchGit) BranchHead(context.Context, string) (string, bool, error) {
	return strings.Repeat("a", 40), true, nil
}

func (g *hostChatSwitchGit) RemoteHead(ctx context.Context, _, _ string) (string, error) {
	// Only the host's CanSwitch query holds both the host loop and engine admission lock.
	if ctx == g.hostCtx {
		g.once.Do(func() { close(g.entered) })
		select {
		case <-g.release:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	return strings.Repeat("a", 40), nil
}

func hostChatWakeDuringSwitch(t *testing.T) {
	h, model := newHostFixture(t)
	parent := contractContext(t)
	ctx, cancel := context.WithCancel(parent)
	h.binary = filepath.Join(t.TempDir(), "theora.exe")
	h.revision = func() string { return strings.Repeat("a", 40) }
	g := &hostChatSwitchGit{entered: make(chan struct{}), release: make(chan struct{})}
	var capture sync.Once
	h.binaryRevision = func(ctx context.Context, path string) (string, error) {
		capture.Do(func() { g.hostCtx = ctx })
		return readCandidateFixture(ctx, path)
	}
	build := h.build
	h.build = func(ctx context.Context, cfg config.Config, logger *slog.Logger) (engine.Deps, func() error, error) {
		deps, closeStore, err := build(ctx, cfg, logger)
		g.hostGit = hostGit{chatWriteGit: chatWriteGit{dir: cfg.Project.Path}}
		deps.Git = g
		return deps, closeStore, err
	}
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
		close(g.release)
		model.stop()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-parent.Done():
			t.Error("host did not join after switch query cancellation")
		}
	}()
	hostCall(t, model.calls)
	writeTestFile(t, h.binary+".new", strings.Repeat("b", 40))
	designOK(t, writeRuntimeSignal(filepath.Dir(h.home), "replace"))
	connectProjectWake("", port.listener.Addr().String())
	awaitSignal(t, g.entered)
	input.Text = "arrived during switch check"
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
		t.Fatal("chat stop waited for host switch query")
	}
	select {
	case err := <-done:
		done <- err
		t.Fatal("host ended while switch query remained blocked", err)
	default:
	}
	if _, err := os.Stat(h.binary + ".new"); err != nil {
		t.Fatal("pending candidate was not retained", err)
	}
}
