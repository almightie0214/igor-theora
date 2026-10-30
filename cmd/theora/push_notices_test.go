package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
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
	checkPushNoticeJudge(t, p, a, b, now)
	checkPushNoticeWrite(t, p)
	checkPushNoticeBaseline(t)
	checkPushNoticeLate(t, now)
	t.Run("task questions and late display", checkPushTaskQuestions)
}

func checkPushNoticeProjects(t *testing.T, p *pushStore, a, b *store.Store, now time.Time) {
	ctx := context.Background()
	createPushNoticeProject(t, p, a, "a", now)
	createPushNoticeProject(t, p, b, "b", now)
	d, err := p.data()
	if err != nil || len(d.Journal) != 2 || d.Journal[0].Key != d.Journal[1].Key {
		t.Fatal(d, err)
	}
	for _, n := range d.Journal {
		if n.Target != "" {
			t.Fatal(n)
		}
	}
	p = newPushStore(p.home)
	rows, err := pushProjectNotices(ctx, a, consoleProjectSource{ID: "a"})
	if err != nil {
		t.Fatal(err)
	}
	if err = p.recordNotices(rows, false); err != nil {
		t.Fatal(err)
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
	if err != nil || len(rows) != 1 || rows[0].Project != id || rows[0].Body != "답변" || rows[0].URL != "/design/1?project="+id || chat != 1 {
		t.Fatal(rows, err)
	}
	if err = p.recordNotices(rows, false); err != nil {
		t.Fatal(err)
	}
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
	row := consoleRow{"state": "running", "restart_failing": &parentRestartFailing{At: "start", Count: 2}}
	notices := pushSystemNotices(row)
	if len(notices) != 1 {
		t.Fatal(notices)
	}
	if err := p.recordNotices(notices, false); err != nil {
		t.Fatal(err)
	}
	row["restart_failing"] = &parentRestartFailing{At: "start", Count: 8}
	if err := p.recordNotices(pushSystemNotices(row), false); err != nil {
		t.Fatal(err)
	}
	d, err := p.data()
	if err != nil || len(d.Journal) != 3 {
		t.Fatal(d, err)
	}
	row = consoleRow{"state": "stopped", "stopped_at": "time", "stop_reason": "exit"}
	if len(pushSystemNotices(row)) != 1 {
		t.Fatal(row)
	}
	row["stop_reason"] = "user"
	if len(pushSystemNotices(row)) != 0 {
		t.Fatal(row)
	}
}

func checkPushNoticeJudge(t *testing.T, p *pushStore, a, b *store.Store, now time.Time) {
	ctx := context.Background()
	price := 1.0
	judge := &config.Judge{Provider: "typesafe", MonthlyUSDCap: 1, USDPerMillionInput: &price}
	for _, s := range []*store.Store{a, b} {
		if err := s.AddJudgeUsage(ctx, store.JudgeUsage{At: now, Purpose: "lessons", Model: "typesafe:jev", InputTokens: 450000}); err != nil {
			t.Fatal(err)
		}
	}
	sources := []pushJudgeSource{{"a", a}, {"a", a}, {"b", b}}
	rows, err := pushJudgeNotice(ctx, judge, sources, now)
	if err != nil || len(rows) != 1 || rows[0].Key != "judge-90:2027-02" {
		t.Fatal(rows, err)
	}
	if err = p.recordNotices(rows, false); err != nil {
		t.Fatal(err)
	}
	if err = newPushStore(p.home).recordNotices(rows, false); err != nil {
		t.Fatal(err)
	}
	d, err := p.data()
	if err != nil || len(d.Journal) != 4 {
		t.Fatal(d, err)
	}
	checkPushJudgeExcluded(t, judge, sources, now)
	t.Run("language", func(t *testing.T) { checkPushJudgeLanguage(t, judge, sources, now) })
}

func checkPushJudgeLanguage(t *testing.T, judge *config.Judge, sources []pushJudgeSource, now time.Time) {
	home := projectHome(t)
	p := newPushStore(t.TempDir())
	origin := "https://one.ts.net"
	_, device := addPushDevice(t, p, origin, "judge")
	var first pushNotice
	for _, language := range lang.Languages() {
		if err := lang.Save(home, language.Code); err != nil {
			t.Fatal(err)
		}
		rows, err := pushJudgeNotice(t.Context(), judge, sources, now)
		title := lang.Text(language.Code, "Jev 사용량 알림")
		body := lang.Text(language.Code, "월 상한의 90%%에 도달했습니다 (%s / %s)")
		if language.Code != "ko" && (title == "Jev 사용량 알림" || body == "월 상한의 90%%에 도달했습니다 (%s / %s)") {
			t.Fatal("missing judge translation", language.Code)
		}
		want := []pushNotice{{Key: "judge-90:2027-02", Title: title, Body: fmt.Sprintf(body, "$0.9000", "$1.0000"), URL: "/settings"}}
		if err != nil || !reflect.DeepEqual(rows, want) {
			t.Fatal(language.Code, rows, err)
		}
		if first.Key == "" {
			first = rows[0]
		}
		if err := p.recordNotices(rows, false); err != nil {
			t.Fatal(err)
		}
		stored, code, err := newPushStore(p.home).notices(origin, device, 0)
		if err != nil || code != 200 {
			t.Fatal(stored, code, err)
		}
		notices := stored["notices"].([]consoleRow)
		wantStored := []consoleRow{{"seq": int64(1), "key": first.Key, "project": first.Project, "title": first.Title, "body": first.Body, "url": first.URL}}
		if !reflect.DeepEqual(notices, wantStored) {
			t.Fatal("language change rewrote journal", notices)
		}
		project, err := pushProjectNotices(t.Context(), sources[0].Store, consoleProjectSource{ID: "a"})
		want = []pushNotice{{Key: "turn:1", Project: "a", Body: "답변", Title: "대화", URL: "/design/1?project=a"}}
		if err != nil || !reflect.DeepEqual(project, want) {
			t.Fatal("user text changed", project, err)
		}
	}
}

func checkPushJudgeExcluded(t *testing.T, judge *config.Judge, sources []pushJudgeSource, now time.Time) {
	ctx := context.Background()
	var rows []pushNotice
	var err error
	for _, j := range []*config.Judge{{Provider: "typesafe"}, {Provider: "typesafe", URL: "http://localhost", MonthlyUSDCap: 1}, {Provider: "codex", MonthlyUSDCap: 1}} {
		rows, err = pushJudgeNotice(ctx, j, sources, now)
		if err != nil || len(rows) != 0 {
			t.Fatal(rows, err)
		}
	}
	rows, err = pushJudgeNotice(ctx, judge, sources, now.AddDate(0, 1, 0))
	if err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
	rows, err = pushJudgeNotice(ctx, judge, sources[:2], now)
	if err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
}

func checkPushNoticeLate(t *testing.T, now time.Time) {
	ctx := context.Background()
	s := pushNoticeStore(t)
	p := newPushStore(t.TempDir())
	_, first, err := s.AddDesignTurn(ctx, 0, store.DesignTurnInput{Text: "first"}, now)
	designOK(t, err)
	_, second, err := s.AddDesignTurn(ctx, 0, store.DesignTurnInput{Text: "second"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.AnswerDesignTurn(ctx, second, 0, "", store.DesignTurnMeta{Notice: "notice"}, now); err != nil {
		t.Fatal(err)
	}
	rows, err := pushProjectNotices(ctx, s, consoleProjectSource{ID: "late"})
	if err != nil || len(rows) != 1 || rows[0].Body != "notice" {
		t.Fatal(rows, err)
	}
	if err = p.recordNotices(rows, false); err != nil {
		t.Fatal(err)
	}
	if err = s.FailDesignTurn(ctx, first, 0, "error", store.DesignTurnMeta{}); err != nil {
		t.Fatal(err)
	}
	rows, err = pushProjectNotices(ctx, s, consoleProjectSource{ID: "late"})
	if err != nil || len(rows) != 2 || rows[0].Body != "error" {
		t.Fatal(rows, err)
	}
	if err = p.recordNotices(rows, false); err != nil {
		t.Fatal(err)
	}
	d, err := p.data()
	if err != nil || len(d.Journal) != 2 || d.Journal[1].Body != "error" {
		t.Fatal(d, err)
	}
}

func checkPushNoticeBaseline(t *testing.T) {
	p := newPushStore(t.TempDir())
	old := []pushNotice{{Project: "a", Key: "turn:1"}, {Project: "a", Key: "delivery:2"}, {Project: "a", Key: "approval:3:4"}}
	if err := p.recordNotices(old, true); err != nil {
		t.Fatal(err)
	}
	p = newPushStore(p.home)
	if err := p.recordNotices(old, false); err != nil {
		t.Fatal(err)
	}
	d, err := p.data()
	if err != nil || len(d.Journal) != 1 || d.Journal[0].Key != "approval:3:4" {
		t.Fatal(d, err)
	}
	if err := p.recordNotices([]pushNotice{{Project: "a", Key: "turn:2", Target: "other"}}, false); err != nil {
		t.Fatal(err)
	}
	d, err = p.data()
	if err != nil || len(d.Journal) != 2 || d.Journal[1].Target != "" {
		t.Fatal(d, err)
	}
}

func checkPushNoticeWrite(t *testing.T, p *pushStore) {
	before, err := p.data()
	if err != nil {
		t.Fatal(err)
	}
	p.write = func(string, any) error { return errors.New("write failed") }
	if err = p.recordNotices([]pushNotice{{Key: "failure", Target: "one"}}, false); err == nil {
		t.Fatal("missing write failure")
	}
	after, err := p.data()
	if err != nil || after.Seq != before.Seq || after.Keys["\x00failure"] {
		t.Fatal(after, err)
	}
}
