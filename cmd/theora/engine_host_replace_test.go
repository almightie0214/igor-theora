package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/engine"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type hostSwitchAttempt struct {
	hostSwitchFixture
	checks []bool
}

func (p *hostSwitchAttempt) CanSwitch(ctx context.Context, forced bool) (bool, error) {
	p.checks = append(p.checks, forced)
	return p.hostSwitchFixture.CanSwitch(ctx)
}

func hostSwitchCheckLog(t *testing.T) {
	t.Run("head changes while locking", hostSwitchHeadLog)
	for _, tc := range []struct {
		name            string
		projects        []hostSwitchProject
		paths, verdicts []any
		forced, ready   bool
		err             string
	}{
		{name: "empty", paths: []any{}, verdicts: []any{}, ready: true},
		{name: "safe and unsafe", projects: []hostSwitchProject{{path: "one", engine: &hostSwitchAttempt{hostSwitchFixture: hostSwitchFixture{safe: true}}}, {path: "two", engine: &hostSwitchAttempt{}}}, paths: []any{"one", "two"}, verdicts: []any{"safe", "unsafe"}},
		{name: "query error", projects: []hostSwitchProject{{path: "one", engine: &hostSwitchAttempt{hostSwitchFixture: hostSwitchFixture{err: errors.New("query failed")}}}, {path: "two", engine: &hostSwitchAttempt{hostSwitchFixture: hostSwitchFixture{safe: true}}}}, paths: []any{"one", "two"}, verdicts: []any{"error: query failed"}, err: "query failed"},
		{name: "deadline safe", projects: []hostSwitchProject{{path: "one", engine: &hostSwitchAttempt{hostSwitchFixture: hostSwitchFixture{safe: true}}}, {path: "two", engine: &hostSwitchAttempt{hostSwitchFixture: hostSwitchFixture{safe: true}}}}, paths: []any{"one", "two"}, verdicts: []any{"safe", "safe"}, forced: true, ready: true},
		{name: "deadline unsafe", projects: []hostSwitchProject{{path: "one", engine: &hostSwitchAttempt{}}, {path: "two", engine: &hostSwitchAttempt{hostSwitchFixture: hostSwitchFixture{safe: true}}}}, paths: []any{"one", "two"}, verdicts: []any{"unsafe", "safe"}, forced: true},
		{name: "deadline query error", projects: []hostSwitchProject{{path: "one", engine: &hostSwitchAttempt{hostSwitchFixture: hostSwitchFixture{safe: true}}}, {path: "two", engine: &hostSwitchAttempt{hostSwitchFixture: hostSwitchFixture{err: errors.New("query failed")}}}}, paths: []any{"one", "two"}, verdicts: []any{"safe", "error: query failed"}, forced: true, err: "query failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs := &hostLogBuffer{}
			at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
			r := hostReplace{logger: logs.logger(), now: func() time.Time { return at }}
			r.setSource("source")
			source := r.project("source")
			source.Ready("next")
			source.Ready("next")
			if tc.forced {
				at = at.Add(3 * time.Minute)
			}
			ready, err := r.decide(contractContext(t), tc.projects)
			if ready != tc.ready || (err != nil) != (tc.err != "") {
				t.Fatal(ready, err)
			}
			if err != nil && err.Error() != tc.err {
				t.Fatal(err)
			}
			for _, project := range tc.projects[:len(tc.verdicts)] {
				checks := project.engine.(*hostSwitchAttempt).checks
				if len(checks) != 1 || checks[0] != tc.forced {
					t.Fatal("incorrect forced checks", project.path, checks)
				}
			}
			rows := logs.records(t)
			pending := hostLogIndex(t, rows, -1, map[string]any{"msg": "switch pending", "head": "next", "source": "source", "since": "2026-01-01T00:00:00Z", "level": "INFO"})
			var wantError any
			if tc.err != "" {
				wantError = tc.err
			}
			check := hostLogIndex(t, rows, pending, map[string]any{"msg": "switch check", "head": "next", "forced": tc.forced, "projects": tc.paths, "verdicts": tc.verdicts, "ready": tc.ready, "error": wantError, "level": "INFO"})
			if tc.ready {
				hostLogIndex(t, rows, check, map[string]any{"msg": "switch decided", "head": "next", "forced": tc.forced, "projects": tc.paths, "level": "INFO"})
			}
			wantCount := 2
			if tc.ready {
				wantCount++
			}
			if len(rows) != wantCount {
				t.Fatal("unexpected records", rows)
			}
			source.Ready("new head")
			rows = logs.records(t)
			hostLogIndex(t, rows, len(rows)-2, map[string]any{"msg": "switch pending", "head": "new head", "source": "source", "since": "2026-01-01T00:00:00Z"})
		})
	}
}

type hostSwitchWait struct {
	hostSwitchAttempt
	locking chan struct{}
	proceed chan struct{}
}

func (p *hostSwitchWait) LockSwitch() {
	close(p.locking)
	<-p.proceed
	p.hostSwitchAttempt.LockSwitch()
}

func hostSwitchHeadLog(t *testing.T) {
	ctx := contractContext(t)
	logs := &hostLogBuffer{}
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	r := hostReplace{logger: logs.logger(), now: func() time.Time { return at }}
	r.setSource("source")
	source := r.project("source")
	source.Ready("first")
	p := &hostSwitchWait{hostSwitchAttempt: hostSwitchAttempt{hostSwitchFixture: hostSwitchFixture{safe: true}}, locking: make(chan struct{}), proceed: make(chan struct{}, 1)}
	defer close(p.proceed)
	done := make(chan error, 1)
	go func() {
		ready, err := r.decide(ctx, []hostSwitchProject{{path: "source", engine: p}})
		if err == nil && !ready {
			err = errors.New("safe project did not switch")
		}
		done <- err
	}()
	select {
	case <-p.locking:
	case <-ctx.Done():
		t.Fatal("host did not try the project lock")
	}
	source.Ready("second")
	p.proceed <- struct{}{}
	select {
	case err := <-done:
		designOK(t, err)
	case <-ctx.Done():
		t.Fatal("host did not finish its switch check")
	}
	rows := logs.records(t)
	first := hostLogIndex(t, rows, -1, map[string]any{"msg": "switch pending", "head": "first"})
	second := hostLogIndex(t, rows, first, map[string]any{"msg": "switch pending", "head": "second"})
	check := hostLogIndex(t, rows, second, map[string]any{"msg": "switch check", "head": "second", "ready": true, "projects": []any{"source"}, "verdicts": []any{"safe"}})
	hostLogIndex(t, rows, check, map[string]any{"msg": "switch decided", "head": "second", "forced": false, "projects": []any{"source"}})
	if len(rows) != 4 || !p.cancelled {
		t.Fatal("decision did not match the locked project", rows, p.cancelled)
	}
}

func hostRestartObservation(t *testing.T) {
	h, calls := newHostBuildFixture(t)
	calls.finish = true
	at := time.Date(2026, 10, 25, 12, 34, 56, 0, time.FixedZone("fixture", 9*60*60))
	h.clock = chatWriteClock{at: at}
	h.replace.now = h.clock.Now
	a, b := hostEntry(t, "a"), hostEntry(t, "b")
	hostRegistry(t, a, b)
	ctx, cancel := context.WithCancel(contractContext(t))
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- h.Run(ctx) }()
	select {
	case err := <-done:
		var restart *engine.ErrRestartInto
		if !errors.As(err, &restart) {
			t.Fatal("host did not request binary replacement", err)
		}
	case <-ctx.Done():
		t.Fatal("host did not complete replacement")
	}
	state, err := readEngineState()
	designOK(t, err)
	var observed struct {
		At     time.Time `json:"at"`
		Reason string    `json:"reason"`
	}
	designOK(t, json.Unmarshal(state["last_restart"], &observed))
	if !observed.At.Equal(at) || observed.At.Location() != time.UTC || observed.Reason != "rebuild: "+strings.Repeat("b", 40) {
		t.Fatal("host replacement observation lost during project shutdown", string(state["last_restart"]))
	}
	if len(h.projects) != 0 || readFileString(t, h.binary+".new") != "a" {
		t.Fatal("replacement returned before all projects joined or discarded its candidate")
	}
}

func hostCancelledCandidate(t *testing.T) {
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, joined := range []bool{false, true} {
		ctx, cancel := context.WithCancel(contractContext(t))
		r := hostReplace{pending: true, since: at, now: func() time.Time { return at }}
		x := &hostSwitchAttempt{hostSwitchFixture: hostSwitchFixture{safe: true}}
		projects := []hostSwitchProject{{path: "x", engine: x}}
		if joined {
			projects = nil
		}
		cancel()
		ready, err := r.decide(ctx, projects)
		if ready || !errors.Is(err, context.Canceled) || x.cancelled {
			t.Fatalf("cancelled host committed replacement after joined=%v: ready=%v err=%v cancelled=%v", joined, ready, err, x.cancelled)
		}
	}
}

func hostExternalOutcomes(t *testing.T) {
	for _, image := range []string{"", strings.Repeat("a", 40), strings.Repeat("c", 40), "invalid"} {
		t.Run("candidate="+image, func(t *testing.T) {
			h, _ := newHostFixture(t)
			ctx, cancel := context.WithCancel(contractContext(t))
			defer cancel()
			h.binary = filepath.Join(t.TempDir(), "theora.exe")
			h.revision = func() string { return strings.Repeat("a", 40) }
			h.binaryRevision = readCandidateFixture
			at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
			h.replace.now = func() time.Time { return at }
			h.signals = &childSignals{project: filepath.Dir(h.home), ctx: ctx, cancel: cancel}
			if image != "" {
				writeTestFile(t, h.binary+".new", image)
			}
			designOK(t, writeRuntimeSignal(filepath.Dir(h.home), "replace"))
			h.signals.check()
			if !h.signals.takeReplace() {
				t.Fatal("replace signal not consumed")
			}
			h.checkCandidate(ctx)
			assertFileAbsent(t, runtimePath(filepath.Dir(h.home), "replace"))
			pending := image == strings.Repeat("c", 40)
			if h.replace.project("").Pending() != pending {
				t.Fatal("invalid candidate admission", h.replace.pending)
			}
			if !pending {
				return
			}
			deadline := h.replace.deadline()
			if !deadline.Equal(at.Add(3*time.Minute)) || h.replace.source != "" {
				t.Fatal("source-free candidate lacks deadline", deadline)
			}
			p := &hostSwitchAttempt{}
			ready, err := h.replace.decide(ctx, []hostSwitchProject{{engine: p}})
			designOK(t, err)
			if ready || p.cancelled {
				t.Fatal("unsafe external switch")
			}
			h.replace.setSource("source")
			h.replace.project("source").Ready("source-head")
			if h.replace.head != "source-head" || !h.replace.deadline().Equal(deadline) {
				t.Fatal("source Ready did not supersede external offer")
			}
			at = deadline
			ready, err = h.replace.decide(ctx, []hostSwitchProject{{engine: p}})
			designOK(t, err)
			if ready || p.cancelled {
				t.Fatal("external deadline interrupted unsafe work")
			}
			p.safe = true
			ready, err = h.replace.decide(ctx, []hostSwitchProject{{engine: p}})
			designOK(t, err)
			if !ready || !p.cancelled {
				t.Fatal("external deadline did not switch after work became safe")
			}
		})
	}
}

func readCandidateFixture(_ context.Context, path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return binaryVersion(string(data))
}

func hostExternalSignal(t *testing.T) {
	h, _ := newHostFixture(t)
	ctx, cancel := context.WithCancel(contractContext(t))
	defer cancel()
	opts := parentTestOptions(t, "theora.exe", io.Discard, io.Discard)
	h.binary, h.binaryRevision = opts.binary, readCandidateFixture
	writeTestFile(t, h.binary+".new", strings.Repeat("0", 40))
	h.revision = func() string { return strings.Repeat("0", 40) }
	checked := make(chan struct{}, 1)
	h.binaryRevision = func(ctx context.Context, path string) (string, error) {
		head, err := readCandidateFixture(ctx, path)
		checked <- struct{}{}
		return head, err
	}
	port, _, err := openExecutionPort(ctx, "", []string{"127.0.0.1:0"})
	designOK(t, err)
	done := make(chan error, 1)
	go func() { done <- serveHost(ctx, h, port) }()
	awaitSignal(t, checked)
	head := strings.Repeat("c", 40)
	release, err := codex.LockFile(ctx, h.binary+".lock")
	designOK(t, err)
	writeTestFile(t, h.binary+".new", head)
	designOK(t, release())
	designOK(t, writeRuntimeSignal(filepath.Dir(h.home), "replace"))
	connectProjectWake("", port.listener.Addr().String())
	select {
	case err := <-done:
		code, failure := runChild(ctx, "", err)
		if code != 3 || failure != nil || h.replace.source != "" {
			t.Fatal("source-free host did not request replacement", code, failure)
		}
	case <-ctx.Done():
		t.Fatal("external signal did not wake the host")
	}
	assertFileAbsent(t, runtimePath(filepath.Dir(h.home), "replace"))
	r := parentReplacement{}
	designOK(t, r.accept(ctx, h.binary, opts))
	designOK(t, r.complete(h.binary, opts))
	if readFileString(t, h.binary) != head {
		t.Fatal("parent did not install offered revision")
	}
}

func hostExternalBuild(t *testing.T) {
	for _, halt := range []bool{false, true} {
		t.Run("halt="+fmt.Sprint(halt), func(t *testing.T) {
			h, calls := newHostBuildFixture(t)
			ctx, cancel := context.WithCancel(contractContext(t))
			defer cancel()
			h.binaryRevision = readCandidateFixture
			hostRegistry(t, hostEntry(t, "a"))
			designOK(t, h.refresh(ctx))
			hostBuildSignal(t, calls.started)
			head := strings.Repeat("c", 40)
			writeTestFile(t, h.binary+".new", head)
			if halt {
				h.checkCandidate(ctx)
				if !h.replace.project("").Pending() {
					t.Fatal("build in progress rejected external candidate")
				}
			}
			h.signals = &childSignals{ctx: ctx, cancel: cancel, halted: halt}
			cancel()
			err := h.shutdown(context.Canceled)
			code, failure := runChild(ctx, "", err)
			want := 0
			if halt {
				want = 3
			}
			if code != want || failure != nil || readFileString(t, h.binary+".new") != head {
				t.Fatal("shutdown discarded external candidate", code, failure)
			}
			opts := parentOptions{revision: readCandidateFixture, logger: h.logger}
			writeTestFile(t, h.binary, strings.Repeat("a", 40))
			r := parentReplacement{}
			designOK(t, r.accept(contractContext(t), h.binary, opts))
			designOK(t, r.complete(h.binary, opts))
			if readFileString(t, h.binary) != head {
				t.Fatal("next replacement lost external build-time candidate")
			}
		})
	}
}

func hostExternalStartup(t *testing.T) {
	h, calls := newHostBuildFixture(t)
	ctx, cancel := context.WithCancel(contractContext(t))
	defer cancel()
	h.binaryRevision = readCandidateFixture
	head := strings.Repeat("c", 40)
	writeTestFile(t, h.binary, strings.Repeat("a", 40))
	writeTestFile(t, h.binary+".new", head)
	hostRegistry(t, hostEntry(t, "a"))
	designOK(t, h.refresh(ctx))
	hostBuildSignal(t, calls.started)
	if readFileString(t, h.binary+".new") != head {
		t.Fatal("source startup deleted externally published candidate")
	}
	var restart *engine.ErrRestartInto
	if err := h.shutdown(&engine.ErrRestartInto{}); !errors.As(err, &restart) {
		t.Fatal("source startup candidate could not switch", err)
	}
	r := parentReplacement{}
	opts := parentOptions{revision: readCandidateFixture, logger: h.logger}
	designOK(t, r.accept(ctx, h.binary, opts))
	designOK(t, r.complete(h.binary, opts))
	if readFileString(t, h.binary) != head {
		t.Fatal("source startup candidate was not installed")
	}
}

func rejectedHostFixture(t *testing.T) (*engineHost, *hostModel, string) {
	h, model := newHostFixture(t)
	opts := parentTestOptions(t, "theora.exe", io.Discard, io.Discard)
	head := strings.Repeat("a", 40)
	writeTestFile(t, opts.binary+".new", head)
	writeTestFile(t, opts.binary+".old-"+strings.Repeat("0", 12)+"/occupied", "busy")
	r := parentReplacement{}
	code, err := r.next(contractContext(t), "", opts, &parentState{}, &parentFailures{}, 3, 0, nil)
	if code != 0 || err != nil {
		t.Fatal("installation rejection did not return to requesting binary", code, err)
	}
	skip := ""
	for _, entry := range childEnvironment(r.skipHead) {
		if value, ok := strings.CutPrefix(entry, "THEORA_REBUILD_SKIP="); ok {
			skip = value
		}
	}
	if skip != head || readFileString(t, opts.binary+".new") != head || readFileString(t, opts.binary) != strings.Repeat("0", 40) {
		t.Fatal("rejected installation lost its candidate or skip", skip)
	}
	t.Setenv("THEORA_REBUILD_SKIP", skip)
	h.binary, h.binaryRevision = opts.binary, readCandidateFixture
	h.revision = func() string { return strings.Repeat("0", 40) }
	return h, model, head
}

func hostRejectedOperating(t *testing.T) {
	h, model, head := rejectedHostFixture(t)
	ctx, cancel := context.WithCancel(contractContext(t))
	entry := hostEntry(t, "work")
	hostSelectedTask(t, entry, "g")
	hostRegistry(t, entry)
	h.signals = &childSignals{project: filepath.Dir(h.home), ctx: ctx, cancel: cancel}
	done, closed := make(chan error, 1), make(chan struct{})
	go func() { defer close(closed); done <- h.Run(ctx) }()
	defer func() {
		cancel()
		select {
		case <-model.exit:
		default:
			close(model.exit)
		}
		awaitSignal(t, closed)
	}()
	select {
	case req := <-model.calls:
		if !strings.Contains(req.CacheKey, "/g/t/") || h.replace.project("").Pending() {
			t.Fatal("rejected candidate blocked selected work", req.CacheKey)
		}
	case err := <-done:
		t.Fatal("old host exited instead of continuing selected work", err)
	case <-ctx.Done():
		t.Fatal("old host did not admit selected work")
	}
	hostLogIndex(t, model.logs.records(t), -1, map[string]any{"msg": "replacement candidate skipped after failure", "level": "WARN", "head": head})
	if readFileString(t, h.binary+".new") != head {
		t.Fatal("automatic suppression deleted the candidate")
	}
	designOK(t, writeRuntimeSignal(filepath.Dir(h.home), "replace"))
	h.signals.check()
	h.Wake()
	close(model.exit)
	select {
	case err := <-done:
		code, failure := runChild(ctx, "", err)
		if code != 3 || failure != nil {
			t.Fatal("live explicit request did not retry the rejected candidate", code, failure)
		}
	case <-contractContext(t).Done():
		t.Fatal("explicit request did not restart the running host")
	}
}

func hostRejectedOffers(t *testing.T) {
	for _, input := range []string{"startup explicit", "other revision", "source Ready"} {
		t.Run(input, func(t *testing.T) {
			h, _, head := rejectedHostFixture(t)
			ctx, cancel := context.WithCancel(contractContext(t))
			defer cancel()
			h.signals = &childSignals{project: filepath.Dir(h.home), ctx: ctx, cancel: cancel}
			if input == "startup explicit" {
				designOK(t, writeRuntimeSignal(filepath.Dir(h.home), "replace"))
				// serveHost can consume the startup signal before the host's first update.
				h.signals.check()
			}
			if input == "other revision" {
				head = strings.Repeat("b", 40)
				writeTestFile(t, h.binary+".new", head)
			}
			h.checkCandidate(ctx)
			if input == "source Ready" {
				if h.replace.project("").Pending() {
					t.Fatal("rejected startup candidate was not suppressed")
				}
				h.replace.setSource("source")
				head = strings.Repeat("b", 40)
				h.replace.project("source").Ready(head)
			}
			if !h.replace.project("").Pending() || h.replace.head != head {
				t.Fatal("failure skip blocked a new authorized candidate", input, h.replace.head)
			}
			assertFileAbsent(t, runtimePath(filepath.Dir(h.home), "replace"))
		})
	}
}

type hostBlockedGit struct {
	hostGit
	entered chan struct{}
}

func (g hostBlockedGit) AddWorktree(ctx context.Context, _, _, _ string) error {
	close(g.entered)
	<-ctx.Done()
	return ctx.Err()
}

type hostLoopClock struct {
	chatWriteClock
	armed, waiting, proceed chan struct{}
}

func (c *hostLoopClock) Now() time.Time {
	select {
	case <-c.armed:
		close(c.waiting)
		<-c.proceed
	default:
	}
	return c.at
}

type hostCheckWriter struct {
	logs          *hostLogBuffer
	armed, checks chan struct{}
	first         bool
}

func (w *hostCheckWriter) Write(data []byte) (int, error) {
	n, err := w.logs.Write(data)
	if strings.Contains(string(data), `"msg":"switch check"`) {
		if !w.first {
			w.first = true
			w.armed <- struct{}{}
		}
		select {
		case w.checks <- struct{}{}:
		default:
		}
	}
	return n, err
}

func hostDeadlineTimer(t *testing.T) {
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	h := &engineHost{clock: chatWriteClock{at: at}}
	h.replace.since = at
	delay := at.Add(3 * time.Minute).Sub(at)
	timer := time.NewTimer(delay)
	defer timer.Stop()
	for _, tc := range []struct {
		name             string
		pending, checked bool
		elapsed          time.Duration
		timer, due       bool
	}{
		{"no pending", false, false, 0, false, false},
		{"future", true, false, time.Minute, true, false},
		{"deadline before check", true, false, 3 * time.Minute, false, true},
		{"deadline checked", true, true, 3 * time.Minute, false, false},
		{"past deadline checked", true, true, 4 * time.Minute, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h.replace.pending, h.replace.forcedChecked = tc.pending, tc.checked
			h.clock = chatWriteClock{at: at.Add(tc.elapsed)}
			deadline, due := h.switchDeadline(timer)
			if (deadline != nil) != tc.timer || due != tc.due {
				t.Fatal("incorrect deadline wait", deadline != nil, due, tc.timer, tc.due)
			}
			timer.Stop()
		})
	}
}

func hostDeadlineLoop(t *testing.T) {
	h, model := newHostFixture(t)
	parent := contractContext(t)
	ctx, cancel := context.WithCancel(parent)
	entry := hostEntry(t, "busy")
	hostSelectedTask(t, entry, "g")
	hostRegistry(t, entry)
	designOK(t, h.loadSettings(ctx))
	key := strings.ToLower(entry.Path)
	h.include(ctx, key, entry)
	p := h.projects[key]
	entered := make(chan struct{})
	p.deps.Git = hostBlockedGit{hostGit: p.deps.Git.(hostGit), entered: entered}
	p.engine = engine.New(p.deps)
	at := time.Date(2026, 1, 1, 0, 3, 0, 0, time.UTC)
	clock := &hostLoopClock{chatWriteClock: chatWriteClock{at: at}, armed: make(chan struct{}, 1), waiting: make(chan struct{}), proceed: make(chan struct{})}
	h.clock = clock
	writer := &hostCheckWriter{logs: model.logs, armed: clock.armed, checks: make(chan struct{}, 1)}
	h.replace.logger = slog.New(slog.NewJSONHandler(writer, nil))
	h.replace.now = func() time.Time { return at }
	done := make(chan error, 1)
	go func() { done <- h.Run(ctx) }()
	defer func() {
		select {
		case <-clock.proceed:
		default:
			close(clock.proceed)
		}
		cancel()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Error("host did not stop cleanly", err)
			}
		case <-parent.Done():
			t.Error("host did not join")
		}
	}()
	awaitSignal(t, entered)
	h.replace.mu.Lock()
	h.replace.pending, h.replace.head, h.replace.since = true, "next", at.Add(-3*time.Minute)
	h.replace.mu.Unlock()
	h.signal()
	awaitSignal(t, writer.checks)
	awaitSignal(t, clock.waiting)
	rows := model.logs.records(t)
	first := hostLogIndex(t, rows, -1, map[string]any{"msg": "switch check", "forced": true, "ready": false, "projects": []any{entry.Path}, "verdicts": []any{"unsafe"}})
	for _, row := range rows[first+1:] {
		if row["msg"] == "switch check" {
			t.Fatal("host repeated the check before a signal", rows)
		}
	}
	h.signal()
	close(clock.proceed)
	awaitSignal(t, writer.checks)
	select {
	case <-h.notice:
		t.Fatal("forced recheck did not wait for the signal")
	default:
	}
	rows = model.logs.records(t)
	hostLogIndex(t, rows, first, map[string]any{"msg": "switch check", "forced": true, "ready": false, "projects": []any{entry.Path}, "verdicts": []any{"unsafe"}})
}

type hostDeadlineClock struct {
	chatWriteClock
	mu sync.Mutex
	at time.Time
}

func (c *hostDeadlineClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *hostDeadlineClock) set(at time.Time) {
	c.mu.Lock()
	c.at = at
	c.mu.Unlock()
}

type hostDeadlineGit struct {
	hostSourceGit
	mu               sync.Mutex
	armed            bool
	entered, release chan struct{}
}

func (g *hostDeadlineGit) RemoteHead(ctx context.Context, remote, branch string) (string, error) {
	g.mu.Lock()
	armed := g.armed
	g.armed = false
	g.mu.Unlock()
	if armed {
		close(g.entered)
		select {
		case <-g.release:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	return g.hostSourceGit.RemoteHead(ctx, remote, branch)
}

func hostDeadlineDuringCheck(t *testing.T) {
	h, model, entry := hostShutdownFixture(t)
	ctx, cancel := context.WithCancel(contractContext(t))
	defer cancel()
	designOK(t, h.loadSettings(ctx))
	key := strings.ToLower(entry.Path)
	h.include(ctx, key, entry)
	p := h.projects[key]
	g := &hostDeadlineGit{hostSourceGit: p.deps.Git.(hostSourceGit), entered: make(chan struct{}), release: make(chan struct{})}
	p.deps.Git = g
	ticked, proceed := make(chan struct{}, 1), make(chan struct{})
	afterTick := p.deps.AfterTick
	p.deps.AfterTick = func() {
		select {
		case ticked <- struct{}{}:
		default:
		}
		<-proceed
		afterTick()
	}
	p.engine = engine.New(p.deps)
	h.replace.setSource(key)
	h.candidateChecked = true
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	clock := &hostDeadlineClock{at: start.Add(2 * time.Minute)}
	normalStarted := make(chan struct{}, 1)
	h.clock = clock
	h.replace.now = func() time.Time {
		select {
		case normalStarted <- struct{}{}:
		default:
		}
		return clock.Now()
	}
	writer := &hostCheckWriter{logs: model.logs, armed: make(chan struct{}, 1), checks: make(chan struct{}, 1)}
	h.replace.logger = slog.New(slog.NewJSONHandler(writer, nil))
	done, joined := make(chan error, 1), make(chan struct{})
	go func() { defer close(joined); done <- h.Run(ctx) }()
	defer func() {
		cancel()
		model.stop()
		select {
		case <-proceed:
		default:
			close(proceed)
		}
		select {
		case <-g.release:
		default:
			close(g.release)
		}
		awaitSignal(t, joined)
	}()
	hostCall(t, model.calls)
	awaitSignal(t, ticked)
	p.engine.LockSwitch()
	locked := true
	defer func() {
		if locked {
			p.engine.UnlockSwitch()
		}
	}()
	h.replace.mu.Lock()
	h.replace.pending, h.replace.head, h.replace.since = true, "next", start
	h.replace.mu.Unlock()
	h.signal()
	awaitSignal(t, normalStarted)
	g.mu.Lock()
	g.armed = true
	g.mu.Unlock()
	p.engine.UnlockSwitch()
	locked = false
	awaitSignal(t, g.entered)
	clock.set(start.Add(3 * time.Minute))
	close(g.release)
	awaitSignal(t, writer.checks)
	rows := model.logs.records(t)
	first := hostLogIndex(t, rows, -1, map[string]any{"msg": "switch check", "forced": false, "ready": false, "verdicts": []any{"unsafe"}})
	select {
	case <-model.cancelled:
	case <-ctx.Done():
		t.Fatal("deadline crossing did not cancel the read worker")
	}
	close(proceed)
	model.stop()
	select {
	case err := <-done:
		var restart *engine.ErrRestartInto
		if !errors.As(err, &restart) {
			t.Fatal("deadline crossed during a normal check did not switch", err)
		}
	case <-ctx.Done():
		t.Fatal("host did not finish switching")
	}
	rows = model.logs.records(t)
	forced := hostLogIndex(t, rows, first, map[string]any{"msg": "switch check", "forced": true, "ready": true, "verdicts": []any{"safe"}})
	hostLogIndex(t, rows, forced, map[string]any{"msg": "switch decided", "forced": true, "head": "next"})
}

func TestHostReplace(t *testing.T) {
	t.Run("deadline during normal check", hostDeadlineDuringCheck)
	t.Run("deadline timer", hostDeadlineTimer)
	t.Run("deadline host loop waits for signal", hostDeadlineLoop)
	t.Run("rejected candidate keeps host operating", hostRejectedOperating)
	t.Run("rejected candidate new requests", hostRejectedOffers)
	t.Run("external candidate during source startup", hostExternalStartup)
	t.Run("external signal without source", hostExternalSignal)
	t.Run("external offer outcomes", hostExternalOutcomes)
	t.Run("external candidate during source build", hostExternalBuild)
	t.Run("host restart observation after project shutdown", hostRestartObservation)
	t.Run("source handoff", hostSourceHandoff)
	t.Run("pending candidate survives source departure", hostPendingCandidate)
	t.Run("source project", hostBuildSource)
	t.Run("pending holds admission", hostPendingAdmission)
	t.Run("cancelled pending candidate", hostCancelledCandidate)
	t.Run("switch check log", hostSwitchCheckLog)
	for _, tc := range []struct {
		name       string
		safe       bool
		elapsed    time.Duration
		queryError bool
		want       bool
	}{
		{"unsafe waits", false, time.Minute, false, false},
		{"all safe", true, time.Minute, false, true},
		{"deadline unsafe", false, 3 * time.Minute, false, false},
		{"deadline safe", true, 3 * time.Minute, false, true},
		{"query failure", true, time.Minute, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
			r := hostReplace{now: func() time.Time { return at }}
			r.setSource("a")
			a, b := r.project("a"), r.project("b")
			b.Ready("unrelated main")
			if b.BuildEnabled() || a.Pending() || !a.BuildEnabled() {
				t.Fatal("non-source project enabled rebuild")
			}
			a.Ready("first")
			deadline := r.deadline()
			at = at.Add(tc.elapsed)
			a.Ready("second")
			if !a.Pending() || !b.Pending() || !deadline.Equal(r.deadline()) {
				t.Fatal("pending not shared or deadline extended")
			}
			x := &hostSwitchAttempt{hostSwitchFixture: hostSwitchFixture{safe: true}}
			y := &hostSwitchAttempt{hostSwitchFixture: hostSwitchFixture{safe: tc.safe}}
			if tc.queryError {
				y.err = errors.New("query failed")
			}
			ready, err := r.decide(contractContext(t), []hostSwitchProject{{path: "x", engine: x}, {path: "y", engine: y}})
			if ready != tc.want || (err != nil) != tc.queryError || x.cancelled != tc.want || y.cancelled != tc.want {
				t.Fatal("switch was not atomic across projects", ready, err, x.cancelled, y.cancelled)
			}
		})
	}
}
