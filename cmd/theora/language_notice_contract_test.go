package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
)

func TestLanguageNotice(t *testing.T) {
	testHome(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	designOK(t, lang.Save(home, "en"))
	t.Run("inbox language", checkNoticeDelivery)
	t.Run("running stage names", checkNoticeRoleNames)
	t.Run("ready inbox", checkNoticeReadyInbox)
	t.Run("stalled inbox", checkNoticeStalledInbox)
}

func checkNoticeDelivery(t *testing.T) {
	data := consoleData{Engine: consoleRow{"state": "stopped", "stopped_at": "now", "stop_reason": "exit", "last_exit": 1, "restarts": 2}}
	consoleSystemInbox(&data)
	if len(data.Inbox) != 1 || data.Inbox[0]["kind"] != "engine_stopped" {
		t.Fatal("missing engine notice", data.Inbox)
	}
	for _, row := range data.Inbox {
		logNoKorean(t, fmt.Sprint(row["title"], row["text"]))
	}
}

func checkNoticeRoleNames(t *testing.T) {
	for _, tc := range []struct{ code, implementer, merger string }{
		{"ko", "구현자", "조율자"},
		{"en", "Implementer", "Maestro"},
	} {
		if got := consoleRoleName(tc.code, "implement"); got != tc.implementer {
			t.Fatalf("%s implement: %q, want %q", tc.code, got, tc.implementer)
		}
		if got := consoleRoleName(tc.code, "advisor"); got != lang.Text(tc.code, "검토자") {
			t.Fatalf("%s advisor: %q", tc.code, got)
		}
		if got := consoleRoleName(tc.code, "merge"); got != tc.merger {
			t.Fatalf("%s merge: %q, want %q", tc.code, got, tc.merger)
		}
	}
}

func checkNoticeReadyInbox(t *testing.T) {
	testHome(t)
	_, s := projectStore(t)
	consoleReadyDesign(t, s)
	data := consoleData{}
	designOK(t, consoleActionInbox(t.Context(), s, &data, nil))
	if len(data.Inbox) != 1 || data.Inbox[0]["kind"] != "design_ready" {
		t.Fatal(data.Inbox)
	}
	text := data.Inbox[0]["text"].(string)
	title := data.Inbox[0]["title"].(string)
	logNoKorean(t, strings.ReplaceAll(text, title, "USER"))
}

func checkNoticeStalledInbox(t *testing.T) {
	testHome(t)
	_, s := projectStore(t)
	at := time.Date(2026, 10, 25, 12, 0, 0, 0, time.UTC)
	consoleStalledDesign(t, s, 0, []string{"r1-1 → r2-1 → r3-1"}, at)
	data := consoleData{}
	designOK(t, consoleActionInbox(t.Context(), s, &data, nil))
	if len(data.Inbox) != 1 || data.Inbox[0]["kind"] != "design_stalled" {
		t.Fatal(data.Inbox)
	}
	text := data.Inbox[0]["text"].(string)
	title := data.Inbox[0]["title"].(string)
	if strings.Contains(text, "%!") || !strings.Contains(text, "r1") || !strings.Contains(text, "r1-1 → r2-1 → r3-1") {
		t.Fatalf("unexpected stalled text: %q", text)
	}
	logNoKorean(t, strings.ReplaceAll(text, title, "USER"))
	for _, language := range lang.Languages() {
		if language.Code == "ko" {
			continue
		}
		label := lang.Text(language.Code, "검토 멈춤")
		if label == "" || label == "검토 멈춤" {
			t.Fatalf("%s missing stalled label: %q", language.Code, label)
		}
		logNoKorean(t, label)
		msg := fmt.Sprintf(lang.Text(language.Code, "대화 %s의 설계 검토 r%d에서 같은 지적이 두 번 연달아 해결되지 않아(%s) 자동 수정을 멈췄습니다."), "USER", 3, "r1-1 → r2-1 → r3-1")
		if strings.Contains(msg, "%!") || !strings.Contains(msg, "USER") || !strings.Contains(msg, "r3") || !strings.Contains(msg, "r1-1 → r2-1 → r3-1") {
			t.Fatalf("%s invalid stalled text: %q", language.Code, msg)
		}
		logNoKorean(t, msg)
	}
}
