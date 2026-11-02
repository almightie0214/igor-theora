package main

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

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
	t.Run("task questions and late display", checkPushTaskQuestions)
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
	if err != nil || len(rows) != 1 || rows[0] != (pushNotice{Key: "turn:1", Project: id}) || chat != 1 {
		t.Fatal(rows, err)
	}
	fresh, err := p.recordNotices(rows)
	if err != nil || !fresh {
		t.Fatal(fresh, err)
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
	if fresh, err := p.recordNotices(notices); err != nil || !fresh {
		t.Fatal(fresh, err)
	}
	row["restart_failing"] = &parentRestartFailing{At: "start", Count: 8}
	d, err := p.data()
	if err != nil || !d.Keys["\x00restart-failing:start"] {
		t.Fatal("system notice key missing", d, err)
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

func checkPushNoticeJudge(t *testing.T, p *pushStore, now time.Time) {
	rows := judgeNotices(now, .9, 1)
	if !reflect.DeepEqual(rows, []pushNotice{{Key: "jev-warning:2027-02"}}) {
		t.Fatal(rows)
	}
	if fresh, err := p.recordNotices(rows); err != nil || !fresh {
		t.Fatal(fresh, err)
	}
	if fresh, err := newPushStore(p.home).recordNotices(rows); err != nil || fresh {
		t.Fatal("reopened duplicate was fresh", fresh, err)
	}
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
	p.write = func(string, any) error { return errors.New("write failed") }
	if _, err = p.recordNotices([]pushNotice{{Key: "failure"}}); err == nil {
		t.Fatal("missing write failure")
	}
	after, err := p.data()
	if err != nil || !reflect.DeepEqual(after, before) || after.Keys["\x00failure"] {
		t.Fatal(after, err)
	}
}

func checkPushNoticeBaseline(t *testing.T) {
	p := newPushStore(t.TempDir())
	old := []pushNotice{{Project: "a", Key: "turn:1", Baseline: true}, {Project: "a", Key: "delivery:2", Baseline: true}}
	if fresh, err := p.recordNotices(old); err != nil || fresh {
		t.Fatal("baseline key asked for a push", fresh, err)
	}
	p = newPushStore(p.home)
	if fresh, err := p.recordNotices(old); err != nil || fresh {
		t.Fatal("repeated keys asked for a push", fresh, err)
	}
	if fresh, err := p.recordNotices([]pushNotice{{Project: "a", Key: "approval:3:4"}}); err != nil || !fresh {
		t.Fatal(fresh, err)
	}
	if fresh, err := p.recordNotices([]pushNotice{{Project: "a", Key: "turn:2", Baseline: true}, {Project: "b", Key: "turn:2"}}); err != nil || !fresh {
		t.Fatal("mixed baseline set lost its new key", fresh, err)
	}
	d, err := p.data()
	if err != nil || len(d.Keys) != 5 {
		t.Fatal(d, err)
	}
}

func checkPushNoticeEmptyKey(t *testing.T) {
	p := newPushStore(t.TempDir())
	if _, err := p.recordNotices([]pushNotice{{Project: "a"}}); err == nil {
		t.Fatal("empty key accepted")
	}
}
