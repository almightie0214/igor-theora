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
		projects := []hostSwitchEngine{x}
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
			ready, err := r.decide(contractContext(t), []hostSwitchEngine{x, y})
			if ready != tc.want || (err != nil) != tc.queryError || x.cancelled != tc.want || y.cancelled != tc.want {
				t.Fatal("switch was not atomic across projects", ready, err, x.cancelled, y.cancelled)
			}
		})
	}
}
