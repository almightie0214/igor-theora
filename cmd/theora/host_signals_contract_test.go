package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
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
		{name: "halt project close error", signal: "halt", badCandidate: true, code: 1},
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
			if tc.badCandidate {
				build := h.build
				h.build = func(ctx context.Context, cfg config.Config, logger *slog.Logger) (engine.Deps, func() error, error) {
					deps, close, err := build(ctx, cfg, logger)
					return deps, func() error { return errors.Join(close(), errors.New("project close failed")) }, err
				}
			}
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
			writeTestFile(t, h.binary+".new", "pending image")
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
				checkHostShutdownLog(t, model.logs.records(t), filepath.Dir(h.home), entry.Path, tc.signal, tc.pending, tc.decided, tc.badCandidate, tc.keepCandidate)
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

func checkHostShutdownLog(t *testing.T, rows []map[string]any, root, project, signal string, pending, decided, bad, kept bool) {
	enter := hostLogIndex(t, rows, -1, map[string]any{"msg": "host project", "project": project, "event": "enter", "error": nil, "level": "INFO"})
	leave := hostLogIndex(t, rows, enter, map[string]any{"msg": "host project", "project": project, "event": "leave"})
	left := hostLogIndex(t, rows, leave, map[string]any{"msg": "host project", "project": project, "event": "left"})
	cause := signal
	if cause == "" {
		cause = "interrupt"
	}
	last := -1
	if pending {
		last = hostLogIndex(t, rows, last, map[string]any{"msg": "switch pending", "head": "next", "source": strings.ToLower(project)})
		if rows[last]["since"] == nil {
			t.Fatal("missing pending time")
		}
	}
	if decided {
		last = hostLogIndex(t, rows, last, map[string]any{"msg": "switch check", "head": "next", "forced": true, "ready": true, "projects": []any{project}, "verdicts": []any{"safe"}, "error": nil})
		last = hostLogIndex(t, rows, last, map[string]any{"msg": "switch decided", "head": "next", "forced": true, "projects": []any{project}})
	}
	if !kept {
		action, path := "seen", ""
		if signal != "" {
			path = runtimePath(root, signal)
		}
		if signal == "halt" {
			action = "consumed"
		}
		last = hostLogIndex(t, rows, last, map[string]any{"msg": "host signal", "signal": cause, "action": action, "path": path})
	}
	if left > last {
		last = left
	}
	checkHostShutdownSummary(t, rows, last, signal, pending, decided, bad, kept)
	counts := map[any]int{}
	for _, row := range rows {
		counts[row["msg"]]++
	}
	wantSignals := 1
	if kept {
		wantSignals = 0
	}
	if counts["host signal"] != wantSignals || counts["host shutdown"] != 1 {
		t.Fatal("duplicate shutdown or signal log", rows)
	}
}

func checkHostShutdownSummary(t *testing.T, rows []map[string]any, last int, signal string, pending, decided, bad, kept bool) {
	cause, result, candidate := signal, "stop", "not_pending"
	if cause == "" {
		cause = "interrupt"
	}
	if signal == "halt" {
		result = "restart"
	}
	if bad {
		result = "failure"
	}
	if pending {
		candidate = "kept"
	}
	if kept {
		cause, result, candidate = "switch", "restart", "kept"
	}
	level := "INFO"
	if bad {
		level = "WARN"
	}
	last = hostLogIndex(t, rows, last, map[string]any{"msg": "host shutdown", "level": level, "cause": cause, "halted": signal == "halt", "stop_seen": signal == "stop", "pending": pending, "switching": decided, "candidate": candidate, "result": result})
	if (rows[last]["cleanup_error"] != nil) != bad || rows[last]["error"] == nil {
		t.Fatal("shutdown lost original or cleanup error", rows[last])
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
	for _, signal := range []string{"stop", "halt", "quota", "interrupt"} {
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
			if signal == "halt" || signal == "quota" {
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
	if err != nil {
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
