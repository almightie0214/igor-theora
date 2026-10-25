package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/store"
)

func caseHostShutdown(t *testing.T) {
	for _, tc := range []struct {
		name, signal           string
		pending, badCandidate  bool
		decided, keepCandidate bool
		code                   int
	}{
		{name: "halt", signal: "halt", code: 3},
		{name: "halt with pending candidate", signal: "halt", pending: true, code: 3},
		{name: "halt cleanup error", signal: "halt", badCandidate: true, code: 1},
		{name: "stop", signal: "stop"},
		{name: "stop with pending candidate", signal: "stop", pending: true},
		{name: "context cancellation"},
		{name: "context cancellation with pending candidate", pending: true},
		{name: "switch decision without signal", pending: true, decided: true, keepCandidate: true, code: 3},
		{name: "stop after switch decision", signal: "stop", pending: true, decided: true},
		{name: "interrupt after switch decision", pending: true, decided: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, model, entry := hostShutdownFixture(t)
			var elapsed atomic.Int64
			at := h.clock.Now()
			if tc.decided {
				h.replace.now = func() time.Time { return at.Add(time.Duration(elapsed.Load())) }
			}
			ctx, cancel := context.WithCancel(contractContext(t))
			port, _, err := openExecutionPort(ctx, "", []string{"127.0.0.1:0"})
			designOK(t, err)
			remove, err := publishExecutionEndpoint(port)
			designOK(t, err)
			defer remove()
			done := make(chan error, 1)
			go func() { done <- serveHost(ctx, h, port) }()
			defer func() {
				cancel()
				select {
				case <-model.exit:
				default:
					close(model.exit)
				}
			}()
			hostCall(t, model.calls)
			if tc.badCandidate {
				writeTestFile(t, h.binary+".new/occupied", "busy")
			} else {
				writeTestFile(t, h.binary+".new", "pending image")
			}
			if tc.pending {
				h.replace.project(strings.ToLower(entry.Path)).Ready("next")
			}
			if tc.decided {
				elapsed.Store(int64(3 * time.Minute))
				h.Wake()
			} else {
				hostSendShutdown(t, tc.signal, cancel)
			}
			select {
			case <-model.cancelled:
			case <-contractContext(t).Done():
				t.Fatal("host worker was not cancelled")
			}
			if tc.decided && !tc.keepCandidate {
				hostSendShutdown(t, tc.signal, cancel)
			}
			close(model.exit)
			select {
			case err := <-done:
				checkHostShutdown(t, err, h.binary, entry, tc.code, tc.badCandidate, tc.keepCandidate)
			case <-contractContext(t).Done():
				t.Fatal("host did not join its worker")
			}

		})
	}
}

func checkHostShutdown(t *testing.T, err error, binary string, entry projectEntry, wantCode int, badCandidate, keepCandidate bool) {
	code, failure := runChild(context.Background(), "", err)
	if code != wantCode || (failure != nil) != badCandidate {
		t.Fatal("host lost shutdown meaning", code, failure)
	}
	if code == 3 {
		if _, err, reason := parentExit(context.Background(), "", code, nil, nil); err != nil || reason != "" {
			t.Fatal("parent would stop instead of starting the next child", reason, err)
		}
	}
	_, err = os.Stat(binary + ".new")
	if (badCandidate || keepCandidate) && err != nil || !badCandidate && !keepCandidate && !errors.Is(err, os.ErrNotExist) {
		t.Fatal("host shutdown candidate ownership", err)
	}
	s, err := store.Open(filepath.Join(entry.Path, ".theora", "data", "core.sqlite3"))
	designOK(t, err)
	defer s.Close()
	_, turns, err := s.DesignChat(contractContext(t), 1)
	designOK(t, err)
	runs, err := s.ScreenRuns(contractContext(t), []int64{turns[0].RunID})
	designOK(t, err)
	if len(runs) != 1 || runs[0].Status != "interrupted" {
		t.Fatal("shutdown did not record the joined worker", runs)
	}
}

func hostShutdownFixture(t *testing.T) (*engineHost, *hostModel, projectEntry) {
	h, model := newHostFixture(t)
	h.binary = filepath.Join(t.TempDir(), "theora.exe")
	h.revision = func() string { return "base" }
	build := h.build
	h.build = func(ctx context.Context, cfg config.Config, logger *slog.Logger) (engine.Deps, func() error, error) {
		deps, close, err := build(ctx, cfg, logger)
		deps.Git = hostSourceGit{hostGit: hostGit{chatWriteGit: chatWriteGit{dir: cfg.Project.Path}}, present: true}
		return deps, close, err
	}
	entry := hostEntry(t, "source")
	s, err := store.Open(filepath.Join(entry.Path, ".theora", "data", "core.sqlite3"))
	designOK(t, err)
	_, _, err = s.AddDesignTurn(contractContext(t), 0, store.DesignTurnInput{Text: "work", Model: `{"provider":"codex","model":"fixture","context_tokens":200000}`}, time.Now())
	designOK(t, err)
	designOK(t, s.Close())
	hostRegistry(t, entry)
	return h, model, entry
}

func hostSendShutdown(t *testing.T, signal string, cancel context.CancelFunc) {
	if signal == "" {
		cancel()
		return
	}
	if signal == "stop" {
		designOK(t, writeRuntimeSignal("", signal))
		connectProjectWake("", "")
		return
	}
	project, s := projectStore(t)
	_, err := s.SetRunControl(contractContext(t), store.RunControl{Mode: store.ControlRunning}, nil)
	designOK(t, err)
	result, err := controlRun(contractContext(t), s, project, "", "halt", "")
	designOK(t, err)
	if result.Child != os.Getpid() || result.Control.Mode != store.ControlStopped {
		t.Fatal("contract zero halt did not reach the home child", result)
	}
}
