package main

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/almightie0214/igor-theora/core/engine"
	"strings"
	"testing"
	"time"
)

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
		{name: "safe and unsafe", projects: []hostSwitchProject{{path: "one", engine: &hostSwitchFixture{safe: true}}, {path: "two", engine: &hostSwitchFixture{}}}, paths: []any{"one", "two"}, verdicts: []any{"safe", "unsafe"}},
		{name: "query error", projects: []hostSwitchProject{{path: "one", engine: &hostSwitchFixture{err: errors.New("query failed")}}, {path: "two", engine: &hostSwitchFixture{safe: true}}}, paths: []any{"one", "two"}, verdicts: []any{"error: query failed"}, err: "query failed"},
		{name: "deadline", projects: []hostSwitchProject{{path: "one", engine: &hostSwitchFixture{}}}, paths: []any{"one"}, verdicts: []any{}, forced: true, ready: true},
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
	hostSwitchFixture
	locking chan struct{}
	proceed chan struct{}
}

func (p *hostSwitchWait) LockSwitch() {
	close(p.locking)
	<-p.proceed
	p.hostSwitchFixture.LockSwitch()
}

func hostSwitchHeadLog(t *testing.T) {
	ctx := contractContext(t)
	logs := &hostLogBuffer{}
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	r := hostReplace{logger: logs.logger(), now: func() time.Time { return at }}
	r.setSource("source")
	source := r.project("source")
	source.Ready("first")
	p := &hostSwitchWait{hostSwitchFixture: hostSwitchFixture{safe: true}, locking: make(chan struct{}), proceed: make(chan struct{}, 1)}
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
		x := &hostSwitchFixture{safe: true}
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

func TestHostReplace(t *testing.T) {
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
		{"deadline", false, 3 * time.Minute, false, true},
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
			x, y := &hostSwitchFixture{safe: true}, &hostSwitchFixture{safe: tc.safe}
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
