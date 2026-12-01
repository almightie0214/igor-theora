package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/store"
)

func caseHostShutdown(t *testing.T) {
	for _, tc := range []struct {
		name, signal string
		closeError   bool
	}{{"stop", "stop", false}, {"stop project close error", "stop", true}, {"context cancellation", "", false}} {
		t.Run(tc.name, func(t *testing.T) {
			h, model, entry := hostShutdownFixture(t)
			if tc.closeError {
				build := h.build
				h.build = func(ctx context.Context, cfg config.Config, logger *slog.Logger) (engine.Deps, func() error, error) {
					deps, close, err := build(ctx, cfg, logger)
					return deps, func() error { return errors.Join(close(), errors.New("project close failed")) }, err
				}
			}
			ctx, cancel := context.WithCancel(contractContext(t))
			defer cancel()
			port, _, err := openExecutionPort(ctx, "", []string{"127.0.0.1:0"})
			designOK(t, err)
			remove, err := publishExecutionEndpoint(port)
			designOK(t, err)
			defer remove()
			done := make(chan error, 1)
			go func() { done <- serveHost(ctx, h, port) }()
			defer model.stop()
			hostCall(t, model.calls)
			hostSendShutdown(t, tc.signal, cancel)
			select {
			case <-model.cancelled:
			case <-contractContext(t).Done():
				t.Fatal("host worker was not cancelled")
			}
			model.stop()
			select {
			case err := <-done:
				checkHostShutdown(t, err, entry, tc.closeError)
				checkHostShutdownLog(t, model.logs.records(t), filepath.Dir(h.home), entry.Path, tc.signal, tc.closeError)
			case <-contractContext(t).Done():
				t.Fatal("host did not join its worker")
			}
		})
	}
}

type hostLogBuffer struct {
	mu   sync.Mutex
	data bytes.Buffer
}

func (b *hostLogBuffer) Write(data []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.data.Write(data)
}

func (b *hostLogBuffer) logger() *slog.Logger {
	return slog.New(slog.NewJSONHandler(b, nil))
}

func (b *hostLogBuffer) text() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.data.String()
}

func (b *hostLogBuffer) output(failed bool, log func(...any)) {
	if failed {
		log(b.text())
	}
}

func (b *hostLogBuffer) records(t *testing.T) []map[string]any {
	rows := []map[string]any{}
	for _, line := range strings.Split(strings.TrimSpace(b.text()), "\n") {
		if line == "" {
			continue
		}
		var row map[string]any
		designOK(t, json.Unmarshal([]byte(line), &row))
		rows = append(rows, row)
	}
	return rows
}

func hostLogIndex(t *testing.T, rows []map[string]any, after int, want map[string]any) int {
	for i := after + 1; i < len(rows); i++ {
		matches := true
		for key, value := range want {
			got, exists := rows[i][key]
			matches = matches && exists && reflect.DeepEqual(got, value)
		}
		if matches {
			return i
		}
	}
	t.Fatalf("missing log after %d: %v; rows: %v", after, want, rows)
	return -1
}

func checkHostShutdownLog(t *testing.T, rows []map[string]any, root, project, signal string, bad bool) {
	enter := hostLogIndex(t, rows, -1, map[string]any{"msg": "host project", "project": project, "event": "enter", "error": nil, "level": "INFO"})
	leave := hostLogIndex(t, rows, enter, map[string]any{"msg": "host project", "project": project, "event": "leave"})
	left := hostLogIndex(t, rows, leave, map[string]any{"msg": "host project", "project": project, "event": "left"})
	cause, path := signal, ""
	if cause == "" {
		cause = "interrupt"
	} else {
		path = runtimePath(root, signal)
	}
	hostLogIndex(t, rows, -1, map[string]any{"msg": "host signal", "signal": cause, "action": "seen", "path": path})
	result, level := "stop", "INFO"
	if bad {
		result, level = "failure", "WARN"
	}
	last := hostLogIndex(t, rows, left, map[string]any{"msg": "host shutdown", "level": level, "cause": cause, "stop_seen": signal == "stop", "result": result})
	if (rows[last]["cleanup_error"] != nil) != bad || rows[last]["error"] == nil {
		t.Fatal("shutdown lost original or cleanup error", rows[last])
	}
	counts := map[any]int{}
	for _, row := range rows {
		counts[row["msg"]]++
	}
	if counts["host signal"] != 1 || counts["host shutdown"] != 1 {
		t.Fatal("duplicate shutdown or signal log", rows)
	}
}

func caseHostShutdownLog(t *testing.T) {
	t.Run("signal records", caseHostSignalLog)
	t.Run("run error", func(t *testing.T) {
		h, model := newHostFixture(t)
		ctx := contractContext(t)
		entry := hostEntry(t, "closed-store")
		designOK(t, h.loadSettings(ctx))
		key := strings.ToLower(entry.Path)
		h.order = []string{key}
		h.include(ctx, key, entry)
		p := h.projects[key]
		designOK(t, p.deps.Store.Close())
		h.startProjects(ctx, false)
		select {
		case err := <-p.runDone:
			if err == nil {
				t.Fatal("closed Store did not fail Reset")
			}
			p.runDone <- err
			h.collect()
			rows := model.logs.records(t)
			at := hostLogIndex(t, rows, -1, map[string]any{"msg": "host project", "project": entry.Path, "event": "run_ended", "level": "WARN", "error": err.Error()})
			hostLogIndex(t, rows, at, map[string]any{"msg": "host project", "project": entry.Path, "event": "leave"})
		case <-ctx.Done():
			t.Fatal("project Run did not end")
		}
	})
	for _, failed := range []bool{false, true} {
		t.Run(fmt.Sprint("output failed=", failed), func(t *testing.T) {
			logs := &hostLogBuffer{}
			logs.logger().Info("joined")
			var output []string
			logs.output(failed, func(args ...any) { output = append(output, fmt.Sprint(args...)) })
			if failed {
				if len(output) != 1 || output[0] != logs.text() {
					t.Fatal("failed fixture lost logs", output)
				}
			} else if len(output) != 0 {
				t.Fatal("passing fixture printed logs", output)
			}
		})
	}
}

func caseHostSignalLog(t *testing.T) {
	for _, signal := range []string{"stop", "quota", "interrupt"} {
		t.Run(signal, func(t *testing.T) {
			testHome(t)
			root, err := engineRoot()
			designOK(t, err)
			logs := &hostLogBuffer{}
			ctx, cancel := context.WithCancel(contractContext(t))
			defer cancel()
			s := &childSignals{logger: logs.logger(), project: root, ctx: ctx, parent: ctx, cancel: cancel, wakeup: make(chan struct{}, 1)}
			for range 2 {
				if signal == "interrupt" {
					cancel()
				} else {
					designOK(t, writeRuntimeSignal("", signal))
				}
				s.check()
			}
			action, path, count := "seen", "", 1
			if signal != "interrupt" {
				path = runtimePath(root, signal)
			}
			if signal == "quota" {
				action, count = "consumed", 2
			}
			rows := logs.records(t)
			if len(rows) != count {
				t.Fatal("signal not deduplicated by observation or consumption", rows)
			}
			for i := range rows {
				hostLogIndex(t, rows, i-1, map[string]any{"msg": "host signal", "signal": signal, "action": action, "path": path, "level": "INFO"})
			}
		})
	}
}

func checkHostShutdown(t *testing.T, err error, entry projectEntry, closeError bool) {
	code, failure := runChild(context.Background(), "", err)
	wantCode := 0
	if closeError {
		wantCode = 1
	}
	if code != wantCode || (failure != nil) != closeError {
		t.Fatal("host lost shutdown meaning", code, failure)
	}
	s, err := store.Open(filepath.Join(entry.Path, ".theora", "data", "core.sqlite3"))
	designOK(t, err)
	defer s.Close()
	_, turns, err := s.DesignChat(contractContext(t), 1)
	designOK(t, err)
	runs, err := s.ScreenRuns(contractContext(t), []int64{turns[0].RunID}, 1<<63-1)
	designOK(t, err)
	if len(runs) != 1 || runs[0].Status != "interrupted" {
		t.Fatal("shutdown did not record the joined worker", runs)
	}
}

func hostShutdownFixture(t *testing.T) (*engineHost, *hostModel, projectEntry) {
	h, model := newHostFixture(t)
	h.revision = func() string { return "base" }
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
	designOK(t, writeRuntimeSignal("", signal))
	connectProjectWake("", "")
}
