package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestPushNotices(t *testing.T) {
	now := time.Date(2027, 1, 31, 23, 30, 0, 0, time.FixedZone("west", -3600))
	a := pushNoticeStore(t)
	b := pushNoticeStore(t)
	p := newPushStore(t.TempDir())
	checkPushNoticeProjects(t, p, a, b, now)
	checkPushNoticeSystem(t, p)
	checkPushNoticeJudge(t, p, now)
	checkPushNoticeWrite(t, p)
	checkPushNoticeBaseline(t)
	checkPushNoticeEmptyKey(t)
	t.Run("chat outbox", checkPushChatOutbox)
	t.Run("excerpts", checkPushExcerpts)
	t.Run("task questions and late display", checkPushTaskQuestions)
	t.Run("registered Goal room title and target", checkPushGoalRoom)
}

func checkPushNoticeProjects(t *testing.T, p *pushStore, a, b *store.Store, now time.Time) {
	createPushNoticeProject(t, p, a, "a", now)
	d, err := p.data()
	if err != nil || !d.Keys["a\x00turn:1"] {
		t.Fatal(d, err)
	}
	createPushNoticeProject(t, p, b, "b", now)
	d, err = p.data()
	if err != nil || !d.Keys["a\x00turn:1"] || !d.Keys["b\x00turn:1"] {
		t.Fatal("same key in two sources collapsed", d, err)
	}
}

func createPushNoticeProject(t *testing.T, p *pushStore, s *store.Store, id string, now time.Time) {
	ctx := context.Background()
	chat, turn, err := s.AddDesignTurn(ctx, 0, store.DesignTurnInput{Text: "대화"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.AnswerDesignTurn(ctx, turn, 0, "**답변**", store.DesignTurnMeta{}, now); err != nil {
		t.Fatal(err)
	}
	rows, err := pushProjectNotices(ctx, s, consoleProjectSource{ID: id})
	if err != nil || len(rows) != 1 || rows[0] != (pushNotice{Key: "turn:1", Project: id, Chat: chat, Title: "대화", Text: "**답변**"}) || chat != 1 {
		t.Fatal(rows, err)
	}
	recordPushNotices(t, p, rows, true)
}

func pushNoticeStore(t *testing.T) *store.Store {
	s, err := store.Open(filepath.Join(t.TempDir(), "db.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}

func checkPushNoticeSystem(t *testing.T, p *pushStore) {
	row := consoleRow{"state": "stopped", "stopped_at": "time", "stop_reason": "exit"}
	notices := pushSystemNotices(row)
	if len(notices) != 1 {
		t.Fatal(notices)
	}
	recordPushNotices(t, p, notices, true)
	d, err := p.data()
	if err != nil || !d.Keys["\x00engine-stopped:time"] {
		t.Fatal("system notice key missing", d, err)
	}
	row["stop_reason"] = "user"
	if len(pushSystemNotices(row)) != 0 {
		t.Fatal(row)
	}
}

func checkPushNoticeJudge(t *testing.T, p *pushStore, now time.Time) {
	rows := judgeNotices(now, .9, 1)
	if !reflect.DeepEqual(rows, []pushNotice{{Key: "jev-warning:2027-02"}}) {
		t.Fatal(rows)
	}
	recordPushNotices(t, p, rows, true)
	recordPushNotices(t, newPushStore(p.home), rows, false)
	if rows := judgeNotices(now, .89, 1); len(rows) != 0 {
		t.Fatal(rows)
	}
	if rows := judgeNotices(now, .9, 0); len(rows) != 0 {
		t.Fatal(rows)
	}
}

func checkPushNoticeWrite(t *testing.T, p *pushStore) {
	before, err := p.data()
	if err != nil {
		t.Fatal(err)
	}
	p.outbox = nil
	p.write = func(string, any) error { return errors.New("write failed") }
	if err = p.recordNotices([]pushNotice{{Key: "failure"}}); err == nil {
		t.Fatal("missing write failure")
	}
	after, err := p.data()
	if err != nil || !reflect.DeepEqual(after, before) || after.Keys["\x00failure"] || len(p.outbox) != 0 {
		t.Fatal(after, err)
	}
}

func checkPushNoticeBaseline(t *testing.T) {
	p := newPushStore(t.TempDir())
	old := []pushNotice{{Project: "a", Key: "turn:1", Baseline: true}, {Project: "a", Key: "delivery:2", Baseline: true}}
	recordPushNotices(t, p, old, false)
	p = newPushStore(p.home)
	recordPushNotices(t, p, old, false)
	recordPushNotices(t, p, []pushNotice{{Project: "a", Key: "approval:3:4"}}, true)
	recordPushNotices(t, p, []pushNotice{{Project: "a", Key: "turn:2", Baseline: true}, {Project: "b", Key: "turn:2"}}, true)
	d, err := p.data()
	if err != nil || len(d.Keys) != 5 {
		t.Fatal(d, err)
	}
}

func checkPushNoticeEmptyKey(t *testing.T) {
	p := newPushStore(t.TempDir())
	if err := p.recordNotices([]pushNotice{{Project: "a"}}); err == nil {
		t.Fatal("empty key accepted")
	}
}

func recordPushNotices(t *testing.T, p *pushStore, notices []pushNotice, fresh bool) {
	t.Helper()
	p.outbox = nil
	designOK(t, p.recordNotices(notices))
	if (len(p.outbox) != 0) != fresh {
		t.Fatalf("outbox = %+v, want fresh=%v", p.outbox, fresh)
	}
}

func checkPushChatOutbox(t *testing.T) {
	project := strings.Repeat("a", 64)
	rows := []pushNotice{
		{Project: project, Key: "turn:1", Chat: 1, Title: "one", Text: "first"},
		{Project: project, Key: "turn:2", Chat: 2, Title: "two", Text: "second"},
		{Project: project, Key: "turn:3", Chat: 1, Title: "one", Text: "last in round"},
		{Project: project, Key: "project", Baseline: true},
	}
	for _, state := range []string{"missing file", "unmarked project", "marked project"} {
		t.Run(state, func(t *testing.T) {
			p := newPushStore(t.TempDir())
			marked := state == "marked project"
			if marked {
				designOK(t, p.recordNotices(rows[3:]))
			} else if state == "unmarked project" {
				designOK(t, p.recordNotices([]pushNotice{{Key: "existing", Baseline: true}}))
			}
			designOK(t, p.recordNotices(rows))
			if !marked {
				if !reflect.DeepEqual(p.outbox, []pushMessage{{}}) {
					t.Fatalf("first project history must be general: %+v", p.outbox)
				}
				return
			}
			if len(p.outbox) != 2 || p.outbox[0].Body != "last in round" {
				t.Fatal(p.outbox)
			}
			for i, message := range p.outbox {
				if message.URL != fmt.Sprintf("/design/%d?source=%s", i+1, project) || message.Tag != fmt.Sprintf("theora:chat:%s:%d", project, i+1) {
					t.Fatal(message)
				}
			}
			newest := pushNotice{Project: project, Key: "turn:4", Chat: 1, Text: "newest"}
			designOK(t, p.recordNotices([]pushNotice{newest}))
			if len(p.outbox) != 2 || p.outbox[0].Body != "newest" {
				t.Fatal("same tag must replace in place", p.outbox)
			}
			encoded, err := json.Marshal(newest)
			designOK(t, err)
			if strings.Contains(string(encoded), "newest") || strings.Contains(string(encoded), "Chat") {
				t.Fatal("transient fields persisted", string(encoded))
			}
			recordPushNotices(t, p, rows, false)
		})
	}
}

func checkPushExcerpts(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{" \t한 줄\n 두\u2003줄 ", "한 줄 두 줄"},
		{strings.Repeat("한", 100), strings.Repeat("한", 100)},
		{strings.Repeat("🙂", 101), strings.Repeat("🙂", 100) + "…"},
		{" \n ", ""},
	} {
		p := newPushStore(t.TempDir())
		designOK(t, p.recordNotices([]pushNotice{{Project: "a", Key: "project", Baseline: true}}))
		designOK(t, p.recordNotices([]pushNotice{{Project: "a", Key: "turn:1", Chat: 1, Title: tc.input, Text: tc.input}}))
		wantTitle, wantBody := tc.want, tc.want
		if tc.want == "" {
			wantTitle, wantBody = "Theora", lang.Text(lang.Current(), "Theora에 새 알림이 있습니다")
		}
		if len(p.outbox) != 1 || p.outbox[0].Title != wantTitle || p.outbox[0].Body != wantBody {
			t.Fatal(p.outbox, tc.want)
		}
	}
}
