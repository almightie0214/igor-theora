package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/store"
)

func caseHostShutdown(t *testing.T) {
	for _, tc := range []struct {
		name, signal          string
		pending, badCandidate bool
		code                  int
	}{
		{"halt", "halt", false, false, 3},
		{"halt with pending candidate", "halt", true, false, 3},
		{"halt cleanup error", "halt", false, true, 1},
		{"stop", "stop", false, false, 0},
		{"stop with pending candidate", "stop", true, false, 0},
		{"context cancellation", "", false, false, 0},
		{"context cancellation with pending candidate", "", true, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, model, entry := hostShutdownFixture(t)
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
			hostSendShutdown(t, tc.signal, cancel)
			select {
			case <-model.cancelled:
			case <-contractContext(t).Done():
				t.Fatal("host worker was not cancelled")
			}
			close(model.exit)
			select {
			case err := <-done:
				checkHostShutdown(t, err, h.binary, entry, tc.code, tc.badCandidate)
			case <-contractContext(t).Done():
				t.Fatal("host did not join its worker")
			}

		})
	}
}

func checkHostShutdown(t *testing.T, err error, binary string, entry projectEntry, wantCode int, badCandidate bool) {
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
	if badCandidate && err != nil || !badCandidate && !errors.Is(err, os.ErrNotExist) {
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
