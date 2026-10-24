package main

import (
	"strings"
	"testing"
)

func caseConsoleParentRestart(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	state := parentState{RestartFailing: &parentRestartFailing{At: "2026-01-02T00:00:00Z", Count: 3, Exit: 1, Stderr: "panic: child\nstack trace"}}
	if err := writeParentState(dir, state); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		inbox := consoleInboxOf(t, s, dir)
		if len(inbox) != 1 || inbox[0]["kind"] != "restart_failing" || inbox[0]["key"] != "restart-failing:"+state.RestartFailing.At || inbox[0]["title"] != "엔진이 반복해서 멈추고 있습니다" || inbox[0]["text"] != "횟수: 3 · 종료 코드: 1\npanic: child" {
			t.Fatal(inbox)
		}
	}
	state.RestartFailing = nil
	state.RestartSteady = "2026-01-02T00:01:00Z"
	if err := writeParentState(dir, state); err != nil {
		t.Fatal(err)
	}
	inbox := consoleInboxOf(t, s, dir)
	if len(inbox) != 1 || inbox[0]["kind"] != "restart_steady" || inbox[0]["title"] != "엔진이 다시 정상으로 돕니다" {
		t.Fatal(inbox)
	}
	if err := consoleInboxWrite(dir, []string{"restart-steady:" + state.RestartSteady}); err != nil {
		t.Fatal(err)
	}
	if inbox := consoleInboxOf(t, s, dir); len(inbox) != 0 {
		t.Fatal(inbox)
	}
}

func caseTelegramParentRestart(t *testing.T) {
	testHome(t)
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	ctx := contractContext(t)
	state := parentState{RestartFailing: &parentRestartFailing{At: "2026-01-02T00:00:00Z", Count: 3, Exit: 1, Stderr: "panic: child\nstack trace"}}
	for i := 0; i < 2; i++ {
		if err := writeParentState(b.project, state); err != nil {
			t.Fatal(err)
		}
		if err := b.notify(ctx, s); err != nil {
			t.Fatal(err)
		}
		state.RestartFailing.Count++
	}
	if len(api.sends) != 1 || api.sends[0]["text"] != "엔진이 반복해서 멈추고 있습니다\n횟수: 3 · 종료 코드: 1\npanic: child" {
		t.Fatal(api.sends)
	}
	state.RestartFailing = nil
	state.RestartSteady = "2026-01-02T00:01:00Z"
	if err := writeParentState(b.project, state); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := b.notify(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	if len(api.sends) != 2 || api.sends[1]["text"] != "엔진이 다시 정상으로 돕니다" {
		t.Fatal(api.sends)
	}
	notices, err := telegramCandidates(ctx, s, b.project)
	if err != nil || len(notices) != 1 || !strings.HasPrefix(notices[0].key, "restart-steady:") {
		t.Fatal(notices, err)
	}
}
