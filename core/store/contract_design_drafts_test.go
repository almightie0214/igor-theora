package store

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDesignDrafts(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	chat, turn := newDesignChat(t, s, "draft chat", at)
	designError(t, s.AnswerDesignTurn(ctx, turn, 17, "answer", DesignTurnMeta{}, at), nil)
	checkDesignDraftRevisions(t, s, chat)
	checkDesignDraftAfterRegistration(t, s, chat, at)
	t.Run("Ready", checkDesignDraftReady)
	t.Run("RegisterOnce", checkDesignDraftRegisterOnce)
	t.Run("RegisteredRevision", checkDesignDraftRegisteredRevision)
}

func checkDesignDraftRevisions(t *testing.T, s *Store, chat int64) {
	ctx, at := context.Background(), designAt()
	for _, tc := range []struct {
		id   string
		want int64
	}{{"first", 1}, {"second", 1}, {"first", 2}, {"first", 3}} {
		revision, err := s.PutDesignDraft(ctx, chat, tc.id, []byte(`{"title":"`+tc.id+` draft","id":"`+tc.id+`"}`), at)
		designError(t, err, nil)
		if revision != tc.want {
			t.Fatalf("%s revision = %d, want %d", tc.id, revision, tc.want)
		}
	}
	drafts, err := s.DesignDrafts(ctx, chat)
	designError(t, err, nil)
	if len(drafts) != 2 || drafts[0].ID != "first" || drafts[0].Revision != 3 || drafts[0].Title != "first draft" || drafts[1].ID != "second" || drafts[1].Revision != 1 {
		t.Fatalf("drafts = %+v", drafts)
	}
	// One draft's Goal link is independent of the other's and survives a resave.
	if _, err := s.db.Exec(`UPDATE design_drafts SET goal_id='registered' WHERE chat_id=? AND id='first'`, chat); err != nil {
		t.Fatal(err)
	}
	revision, err := s.PutDesignDraft(ctx, chat, "first", []byte(`{"title":"edited"}`), at)
	designError(t, err, nil)
	drafts, err = s.DesignDrafts(ctx, chat)
	designError(t, err, nil)
	if revision != 4 || drafts[0].GoalID != "registered" || drafts[1].GoalID != "" || string(drafts[0].Body) != `{"title":"edited"}` {
		t.Fatalf("draft links = %+v", drafts)
	}
	if _, err := s.PutDesignDraft(ctx, chat, " ", nil, at); err == nil {
		t.Fatal("accepted a draft without an id")
	}
}

// A chat that owns a registered Goal still takes input, draft saves and dispatch.
func checkDesignDraftAfterRegistration(t *testing.T, s *Store, chat int64, at time.Time) {
	ctx := context.Background()
	if _, err := s.db.Exec(`UPDATE design_chats SET goal_id='goal-of-chat',draft='',registering_revision=2,registering_turn_id=1 WHERE id=?`, chat); err != nil {
		t.Fatal(err)
	}
	turn, err := s.AcceptDesignTurn(ctx, chat, DesignTurnInput{Text: "after registration"}, at)
	designError(t, err, nil)
	revision, err := s.PutDesignDraft(ctx, chat, "first", []byte(`{"title":"after"}`), at)
	designError(t, err, nil)
	pending, err := s.PendingDesignTurn(ctx)
	designError(t, err, nil)
	if turn.ID == 0 || revision != 5 || pending == nil || pending.ID != turn.ID {
		t.Fatalf("turn = %+v, revision = %d, pending = %+v", turn, revision, pending)
	}
	// The accepted input clears an older registration marker and its processing
	// answer, so no stale marker blocks later writes.
	stored, _ := readDesignChat(t, s, chat)
	if stored.RegisteringRevision != nil || stored.GoalID != "goal-of-chat" {
		t.Fatalf("stale marker survived accepted input: %+v", stored)
	}
}

const readyCard = `{"id":"ready","title":"Ready design","spec":"design spec","tasks":[{"id":"work","title":"Work","spec":"work spec","touches":["sample.go"],"allowed":["sample.go"]}]}`

func draftPass(t *testing.T, s *Store, chat, revision int64, verdict, delivery, failure string) int64 {
	result := fmt.Sprintf(`{"goal":"ready","revision":%d,"review":{"verdict":%q}}`, revision, verdict)
	run := fieldRun(t, s, "design_review", result, false)
	_, err := s.db.Exec(`INSERT INTO design_turns(chat_id,kind,text,created_at,run_id,answer,delivery,error) VALUES(?,'review','review',?,?,'PASS',?,?)`, chat, timestamp(designAt()), run, delivery, failure)
	designError(t, err, nil)
	return run
}

func readyDraft(t *testing.T, s *Store) int64 {
	ctx, at := context.Background(), designAt()
	chat, turn := newDesignChat(t, s, "Ready chat", at)
	designError(t, s.AnswerDesignTurn(ctx, turn, 17, "answer", DesignTurnMeta{}, at), nil)
	_, err := s.PutDesignDraft(ctx, chat, "ready", []byte(readyCard), at)
	designError(t, err, nil)
	return chat
}

func checkDesignDraftReady(t *testing.T) {
	for _, mode := range []string{"pass", "changed", "changes_requested", "unfinished", "steered", "registered", "registering", "failed", "other-draft"} {
		t.Run(mode, func(t *testing.T) {
			s := newStore(t)
			ctx, at := context.Background(), designAt()
			chat := readyDraft(t, s)
			run := draftPass(t, s, chat, 1, "pass", "done", "")
			changeReadyDraft(t, s, chat, mode)
			ready, err := s.DesignReady(ctx)
			designError(t, err, nil)
			want := mode == "pass" || mode == "other-draft" || mode == "registering"
			if (len(ready) == 1) != want {
				t.Fatalf("ready = %+v", ready)
			}
			expected := DesignReadyDraft{ChatID: chat, ChatTitle: "Ready chat", ID: "ready", Title: "Ready design", Revision: 1, PassRun: run}
			if want && ready[0] != expected {
				t.Fatal(ready)
			}
			if mode == "pass" {
				checkReadyRegistration(t, s, chat, run)
			}
			if !want || mode == "registering" {
				revision := int64(1)
				if mode == "changed" {
					revision = 2
				}
				_, err := s.RegisterReadyDesign(ctx, chat, "ready", revision, at)
				designError(t, err, ErrDesignNotReady)
			}
		})
	}
}

func changeReadyDraft(t *testing.T, s *Store, chat int64, mode string) {
	ctx, at := context.Background(), designAt()
	switch mode {
	case "changed":
		_, err := s.PutDesignDraft(ctx, chat, "ready", []byte(readyCard), at)
		designError(t, err, nil)
	case "changes_requested":
		draftPass(t, s, chat, 1, mode, "done", "")
	case "unfinished", "steered", "failed":
		delivery, failure := "running", ""
		if mode == "steered" {
			delivery = "steered"
		}
		if mode == "failed" {
			delivery, failure = "done", "stopped"
		}
		draftPass(t, s, chat, 1, "pass", delivery, failure)
	case "registered":
		_, err := s.RegisterReadyDesign(ctx, chat, "ready", 1, at)
		designError(t, err, nil)
	case "registering":
		_, err := s.db.Exec(`UPDATE design_chats SET registering_turn_id=1 WHERE id=?`, chat)
		designError(t, err, nil)
	case "other-draft":
		other := fieldRun(t, s, "design_review", `{"goal":"another","revision":1,"review":{"verdict":"changes_requested"}}`, false)
		_, err := s.db.Exec(`INSERT INTO design_turns(chat_id,kind,text,created_at,run_id,delivery) VALUES(?,'review','other',?,?,'done')`, chat, timestamp(at), other)
		designError(t, err, nil)
	}
}

func checkReadyRegistration(t *testing.T, s *Store, chat, passRun int64) {
	ctx, at := context.Background(), designAt()
	// The engine ends a review PASS with the ready notice, which registration
	// replaces. It is set before any refused call, so a refusal that wrongly
	// wrote the turn would leave the wrong notice behind.
	readyNotice := "r1은 등록 준비가 됐습니다. 등록 요청 전에는 등록하지 않습니다."
	_, err := s.db.Exec(`UPDATE design_turns SET notice=?,unread=0 WHERE chat_id=? AND kind='review' AND run_id=?`, readyNotice, chat, passRun)
	designError(t, err, nil)
	_, err = s.RegisterReadyDesign(ctx, chat, "ready", 2, at)
	designError(t, err, ErrDesignDraftChanged)
	_, err = s.RegisterReadyDesign(ctx, chat+100, "ready", 1, at)
	designError(t, err, sql.ErrNoRows)
	if notice := turnNotice(t, s, chat, passRun); notice != readyNotice {
		t.Fatalf("notice after refused registration = %q", notice)
	}
	card, err := s.RegisterReadyDesign(ctx, chat, "ready", 1, at)
	designError(t, err, nil)
	if string(card) != readyCard {
		t.Fatal(string(card))
	}
	var title string
	designError(t, s.db.QueryRow(`SELECT title FROM goals WHERE id='ready'`).Scan(&title), nil)
	if title != "Ready design" {
		t.Fatal(title)
	}
	// The PASS turn keeps its place and answer, and only its notice changes. The
	// turn was read, so it must stay read: a notice going from non-empty to
	// non-empty does not mark it unread again.
	var answer, notice string
	var unread int
	designError(t, s.db.QueryRow(`SELECT answer,notice,unread FROM design_turns WHERE chat_id=? AND kind='review' AND run_id=?`, chat, passRun).Scan(&answer, &notice, &unread), nil)
	if answer != "PASS" || notice != "Goal ready를 등록했습니다. [Goal 확인](/projects)." || unread != 0 {
		t.Fatalf("answer=%q notice=%q unread=%d", answer, notice, unread)
	}
	_, err = s.RegisterReadyDesign(ctx, chat, "ready", 1, at)
	designError(t, err, ErrDesignNotReady)
	// A refused re-registration also leaves the settled notice alone.
	if notice := turnNotice(t, s, chat, passRun); notice != "Goal ready를 등록했습니다. [Goal 확인](/projects)." {
		t.Fatalf("notice after refused re-registration = %q", notice)
	}
}

func turnNotice(t *testing.T, s *Store, chat, run int64) string {
	var notice string
	designError(t, s.db.QueryRow(`SELECT notice FROM design_turns WHERE chat_id=? AND kind='review' AND run_id=?`, chat, run).Scan(&notice), nil)
	return notice
}

func checkDesignDraftRegisterOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "once.sqlite3")
	s, err := Open(path)
	designError(t, err, nil)
	chat := readyDraft(t, s)
	first := draftPass(t, s, chat, 1, "pass", "done", "")
	designError(t, s.Close(), nil)
	s, err = Open(path)
	designError(t, err, nil)
	defer s.Close()
	var count int
	designError(t, s.db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='trigger' AND name='design_draft_register_once'`).Scan(&count), nil)
	if count != 1 {
		t.Fatal(count)
	}
	// This is the registration UPDATE used before this Goal, not a Go guard.
	_, err = s.db.Exec(`UPDATE design_drafts SET registered_run=? WHERE chat_id=? AND id='ready'`, first, chat)
	designError(t, err, nil)
	for _, revision := range []int64{1, 2} {
		run := draftPass(t, s, chat, revision, "pass", "done", "")
		tx, err := s.db.Begin()
		designError(t, err, nil)
		designError(t, writeDesignGoal(context.Background(), tx, []byte(readyCard), ""), nil)
		_, err = tx.Exec(`UPDATE design_drafts SET registered_run=? WHERE chat_id=? AND id='ready'`, run, chat)
		if revision == 1 {
			if err == nil || !strings.Contains(err.Error(), ErrDesignAlreadyRegistered.Error()) {
				t.Fatalf("duplicate update: %v", err)
			}
			designError(t, tx.Rollback(), nil)
			designError(t, s.db.QueryRow(`SELECT count(*) FROM goals WHERE id='ready'`).Scan(&count), nil)
			if count != 0 {
				t.Fatal("Goal write survived aborted transaction")
			}
		} else {
			designError(t, err, nil)
			designError(t, tx.Commit(), nil)
		}
	}
}

func checkDesignDraftRegisteredRevision(t *testing.T) {
	for _, result := range []string{"valid", "missing", "malformed", "absent-run"} {
		t.Run(result, func(t *testing.T) {
			s := newStore(t)
			ctx, at := context.Background(), designAt()
			chat := readyDraft(t, s)
			run := draftPass(t, s, chat, 1, "pass", "done", "")
			if result == "missing" || result == "malformed" {
				raw := `{}`
				if result == "malformed" {
					raw = `not json`
				}
				run = fieldRun(t, s, "design_review", raw, false)
			}
			if result == "absent-run" {
				run = 99999
			}
			_, err := s.db.Exec(`UPDATE design_drafts SET registered_run=? WHERE chat_id=? AND id='ready'`, run, chat)
			designError(t, err, nil)
			_, err = s.PutDesignDraft(ctx, chat, "ready", []byte(readyCard), at)
			designError(t, err, nil)
			draftPass(t, s, chat, 2, "pass", "done", "")
			drafts, draftErr := s.DesignDrafts(ctx, chat)
			ready, readyErr := s.DesignReady(ctx)
			if result == "valid" {
				designError(t, draftErr, nil)
				designError(t, readyErr, nil)
				if len(drafts) != 1 || drafts[0].RegisteredRevision != 1 || drafts[0].Revision != 2 || len(ready) != 1 {
					t.Fatalf("drafts=%+v ready=%+v", drafts, ready)
				}
				_, err = s.RegisterReadyDesign(ctx, chat, "ready", 2, at)
				designError(t, err, nil)
			} else {
				if draftErr == nil || readyErr == nil {
					t.Fatalf("unreadable registration: drafts=%v ready=%v", draftErr, readyErr)
				}
				if _, err = s.RegisterReadyDesign(ctx, chat, "ready", 2, at); err == nil {
					t.Fatal("registered with unreadable registration result")
				}
			}
		})
	}
}
