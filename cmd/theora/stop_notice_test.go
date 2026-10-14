package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTelegramEngineStopped(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	baseline := len(api.sends)
	for i, reason := range []string{"exit", "maestro", "port"} {
		at := []string{"2026-10-14T10:00:00Z", "2026-10-14T11:00:00Z", "2026-10-14T12:00:00Z"}[i]
		state := parentState{StopReason: reason, StoppedAt: at, LastExit: 2, Restarts: 3}
		if err := writeParentState(b.project, state); err != nil {
			t.Fatal(err)
		}
		for tick := 0; tick < 2; tick++ {
			if err := b.notify(ctx, s); err != nil {
				t.Fatal(err)
			}
			if len(api.sends) != baseline+i+1 {
				t.Fatalf("tick %d sends: %+v", tick, api.sends)
			}
		}
		text := api.sends[len(api.sends)-1]["text"].(string)
		for _, want := range []string{"🛑 엔진이 멈췄다", "이유: " + reason, "마지막 exit code: 2", "restarts: 3", at, "콘솔에서 다시 시작"} {
			if !strings.Contains(text, want) {
				t.Fatalf("missing %q: %s", want, text)
			}
		}
		if exists, err := s.HasTelegramMessage(ctx, "engine-stopped:"+at); err != nil || !exists {
			t.Fatalf("incident key missing: %v %v", exists, err)
		}
	}
}

func TestTelegramEngineStoppedSilent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	baseline := len(api.sends)
	for _, state := range []parentState{
		{StopReason: "user", StoppedAt: "user-stop"},
		{StoppedAt: "no-reason"},
		{StopReason: "exit"},
		{StopReason: "unknown", StoppedAt: "unknown-stop"},
		{StopReason: "exit", StoppedAt: "running", PID: os.Getpid()},
	} {
		if err := writeParentState(b.project, state); err != nil {
			t.Fatal(err)
		}
		if err := b.notify(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(filepath.Join(b.project, ".theora", "data", "run.state")); err != nil {
		t.Fatal(err)
	}
	if err := b.notify(ctx, s); err != nil || len(api.sends) != baseline {
		t.Fatalf("silent cases: sends=%+v err=%v", api.sends, err)
	}
}

func TestConsoleEngineStoppedInbox(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	ctx := context.Background()
	for _, tc := range []struct {
		reason, at string
		pid        int
		want       int
	}{
		{"exit", "2026-10-14T10:00:00Z", 0, 1},
		{"maestro", "2026-10-14T11:00:00Z", 0, 1},
		{"port", "2026-10-14T12:00:00Z", 0, 1},
		{"user", "2026-10-14T13:00:00Z", 0, 0},
		{"", "2026-10-14T14:00:00Z", 0, 0},
		{"exit", "", 0, 0},
		{"unknown", "2026-10-14T15:00:00Z", 0, 0},
		{"exit", "2026-10-14T16:00:00Z", os.Getpid(), 0},
	} {
		if err := writeParentState(dir, parentState{StopReason: tc.reason, StoppedAt: tc.at, PID: tc.pid, LastExit: 2, Restarts: 4}); err != nil {
			t.Fatal(err)
		}
		d, err := consoleSnapshot(ctx, s, dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(d.Inbox) != tc.want {
			t.Fatalf("%+v: inbox=%+v", tc, d.Inbox)
		}
		if tc.want == 0 {
			continue
		}
		n := d.Inbox[0]
		if n["kind"] != "engine_stopped" || n["at"] != tc.at || n["key"] != "engine-stopped:"+tc.at || n["title"] != "🛑 엔진이 멈췄다" {
			t.Fatal(n)
		}
		for _, want := range []string{tc.reason, "마지막 exit code: 2", "restarts: 4", tc.at, "콘솔에서 다시 시작"} {
			if !strings.Contains(n["text"].(string), want) {
				t.Fatalf("missing %q: %+v", want, n)
			}
		}
	}
	if err := os.Remove(filepath.Join(dir, ".theora", "data", "run.state")); err != nil {
		t.Fatal(err)
	}
	d, err := consoleSnapshot(ctx, s, dir)
	if err != nil || len(d.Inbox) != 0 {
		t.Fatal(d.Inbox, err)
	}
}
