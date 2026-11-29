package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestDesignDrafts(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	chat, turn := newDesignChat(t, s, "draft chat", at)
	designError(t, s.AnswerDesignTurn(ctx, turn, 17, "answer", DesignTurnMeta{}, at), nil)
	checkDesignDraftRevisions(t, s, chat)
	checkDesignDraftAfterRegistration(t, s, chat, at)
	t.Run("Ready", checkDesignDraftReady)
	t.Run("RegisteredRevision", checkDesignDraftRegisteredRevision)
	t.Run("DependencyLists", checkDesignDraftDependencyLists)
	t.Run("RelatedGoals", checkRelatedDrafts)
	t.Run("RegisterClosesCards", checkRegisterClosesCards)
}

func checkDesignDraftDependencyLists(t *testing.T) {
	for _, row := range []struct {
		name, field string
		want        []string
	}{
		{"omitted", "", []string{"T-3", "T-4"}},
		{"empty", `,"deps":[]`, []string{"T-3", "T-4"}},
		{"nonempty", `,"deps":["T-4","G-1/T-1"]`, []string{"T-4", "G-1/T-1"}},
	} {
		t.Run(row.name, func(t *testing.T) {
			s := newStore(t)
			ctx, at := context.Background(), designAt()
			addGoalText(t, s, `{"title":"Other","spec":"s","tasks":[{"title":"T","spec":"s","touches":["core/"]}]}`)
			base := strings.Replace(readyCard, `"touches":["sample.go"]`, `"deps":["2","3"],"touches":["sample.go"]`, 1)
			base = strings.TrimSuffix(base, "]}") + `,{"title":"A","spec":"s","touches":["core/"]},{"title":"B","spec":"s","touches":["core/"]}]}`
			addGoalText(t, s, base)
			chat := readyDraft(t, s)
			card := fmt.Sprintf(`{"id":"G-2","title":"Ready design","spec":"design spec","tasks":[{"id":"T-2","title":"Work"%s,"spec":"work spec","touches":["sample.go"],"allowed":["sample.go"]},{"id":"T-4","title":"B","spec":"s","touches":["core/"]}]}`, row.field)
			_, revision, err := s.seedDesignDraft(ctx, chat, "D-1", []byte(card), at)
			designError(t, err, nil)
			draftPass(t, s, chat, revision, "pass", "done", "")
			goalID, _, err := s.RegisterReadyDesign(ctx, chat, "D-1", revision, at)
			designError(t, err, nil)
			if goalID != "G-2" {
				t.Fatalf("goalID = %q", goalID)
			}
			tx, err := s.db.BeginTx(ctx, nil)
			designError(t, err, nil)
			deps, err := readGoalDeps(ctx, tx, "G-2")
			designError(t, err, nil)
			designError(t, tx.Rollback(), nil)
			if !samePrefixes(deps["T-2"], row.want) || !reflect.DeepEqual(deps["T-5"], []string{"T-2", "T-3", "T-4"}) {
				t.Fatalf("registered deps: %v; want T-2=%v and omitted review intact", deps, row.want)
			}
		})
	}
}

func checkRegisterClosesCards(t *testing.T) {
	s := newStore(t)
	ctx, at := t.Context(), designAt()
	chat, source, _ := registerChoiceSource(t, s)
	otherChat, otherSource, _ := registerChoiceSource(t, s)
	otherRun := fieldRun(t, s, "design_review", `{"draft":"D-2","revision":1,"review":{"verdict":"pass"}}`, false)
	var untouched []int64
	untouched = append(untouched, otherSource)
	for _, row := range []struct {
		kind, card string
		run        int64
	}{{"", choiceCard, 0}, {"review", registerChoiceCard, otherRun}} {
		res, err := s.db.Exec(`INSERT INTO design_turns(chat_id,kind,text,created_at,run_id,delivery,answer,accepts_choices,decision) VALUES(?,?,'other',?,?,'done','answer',1,?)`, chat, row.kind, timestamp(at), row.run, row.card)
		designError(t, err, nil)
		id, err := res.LastInsertId()
		designError(t, err, nil)
		untouched = append(untouched, id)
	}
	_, beforeOther := readDesignChat(t, s, otherChat)
	_, _, err := s.RegisterReadyDesign(ctx, chat, "D-1", 1, at.Add(time.Minute))
	designError(t, err, nil)
	turn, err := s.DesignTurn(ctx, source)
	designError(t, err, nil)
	if !turn.ChoiceClosedAt.Equal(at.Add(time.Minute)) {
		t.Fatal("registration left its card open", turn)
	}
	for _, id := range untouched {
		turn, err := s.DesignTurn(ctx, id)
		designError(t, err, nil)
		if !turn.ChoiceClosedAt.IsZero() {
			t.Fatal("registration closed unrelated card", turn)
		}
	}
	_, afterOther := readDesignChat(t, s, otherChat)
	if !reflect.DeepEqual(beforeOther, afterOther) {
		t.Fatal("registration changed other conversation")
	}
}

func checkDesignDraftRevisions(t *testing.T, s *Store, chat int64) {
	ctx, at := context.Background(), designAt()
	for _, tc := range []struct {
		id, wantID, label string
		want              int64
	}{{"", "D-1", "first", 1}, {"", "D-2", "second", 1}, {"D-1", "D-1", "first", 2}, {"D-1", "D-1", "first", 3}} {
		gotID, revision, err := s.seedDesignDraft(ctx, chat, tc.id, []byte(`{"title":"`+tc.label+` draft","id":"`+tc.label+`"}`), at)
		designError(t, err, nil)
		if gotID != tc.wantID || revision != tc.want {
			t.Fatalf("%s = (%s, %d), want (%s, %d)", tc.id, gotID, revision, tc.wantID, tc.want)
		}
	}
	checkDesignDraftInvalidIDs(t, s, chat, at)
	drafts, err := s.DesignDrafts(ctx, chat)
	designError(t, err, nil)
	if len(drafts) != 2 || drafts[0].ID != "D-1" || drafts[0].Seq != 1 || drafts[0].Revision != 3 || drafts[0].Title != "first draft" {
		t.Fatalf("first draft = %+v", drafts)
	}
	if drafts[1].ID != "D-2" || drafts[1].Seq != 2 || drafts[1].Revision != 1 {
		t.Fatalf("second draft = %+v", drafts)
	}
	checkDesignDraftLinkedUpdate(t, s, chat, at)
}

func checkDesignDraftLinkedUpdate(t *testing.T, s *Store, chat int64, at time.Time) {
	ctx := context.Background()
	addGoalText(t, s, seqGoal("registered", "work"))
	if _, err := s.db.Exec(`UPDATE design_drafts SET goal_id='G-1' WHERE chat_id=? AND id='D-1'`, chat); err != nil {
		t.Fatal(err)
	}
	_, revision, err := s.seedDesignDraft(ctx, chat, "D-1", []byte(`{"title":"edited"}`), at)
	designError(t, err, nil)
	drafts, err := s.DesignDrafts(ctx, chat)
	designError(t, err, nil)
	if revision != 4 || drafts[0].GoalID != "G-1" || drafts[1].GoalID != "" || string(drafts[0].Body) != `{"title":"edited"}` {
		t.Fatalf("draft links = %+v", drafts)
	}
}

func checkDesignDraftInvalidIDs(t *testing.T, s *Store, chat int64, at time.Time) {
	ctx := context.Background()
	for _, bad := range []string{"first", "D-0", "D-01"} {
		if _, _, err := s.seedDesignDraft(ctx, chat, bad, []byte(`{"title":"bad"}`), at); err == nil {
			t.Fatalf("invalid draft id %q accepted", bad)
		}
	}
	if _, _, err := s.seedDesignDraft(ctx, chat, "D-9", []byte(`{"title":"missing"}`), at); !errors.Is(err, ErrDesignDraftNotFound) {
		t.Fatalf("missing draft error = %v", err)
	}
}

func checkDesignDraftAfterRegistration(t *testing.T, s *Store, chat int64, at time.Time) {
	ctx := context.Background()
	if _, err := s.db.Exec(`UPDATE design_chats SET goal_id='goal-of-chat',draft='',registering_revision=2,registering_turn_id=1 WHERE id=?`, chat); err != nil {
		t.Fatal(err)
	}
	turn, err := s.AcceptDesignTurn(ctx, chat, DesignTurnInput{Text: "after registration"}, at)
	designError(t, err, nil)
	_, revision, err := s.seedDesignDraft(ctx, chat, "D-1", []byte(`{"title":"after"}`), at)
	designError(t, err, nil)
	pending, err := s.PendingDesignTurns(ctx)
	designError(t, err, nil)
	if turn.ID == 0 || revision != 5 || len(pending) == 0 || pending[0].ID != turn.ID {
		t.Fatalf("turn = %+v, revision = %d, pending = %+v", turn, revision, pending)
	}
	stored, _ := readDesignChat(t, s, chat)
	if stored.RegisteringRevision != nil || stored.GoalID != "goal-of-chat" {
		t.Fatalf("stale marker survived accepted input: %+v", stored)
	}
}

const readyCard = `{"title":"Ready design","spec":"design spec","tasks":[{"title":"Work","spec":"work spec","touches":["sample.go"],"allowed":["sample.go"]}]}`

func draftPass(t *testing.T, s *Store, chat, revision int64, verdict, delivery, failure string) int64 {
	result := fmt.Sprintf(`{"draft":"D-1","revision":%d,"review":{"verdict":%q}}`, revision, verdict)
	run := fieldRun(t, s, "design_review", result, false)
	_, err := s.db.Exec(`INSERT INTO design_turns(chat_id,kind,text,created_at,run_id,answer,delivery,error) VALUES(?,'review','review',?,?,'PASS',?,?)`, chat, timestamp(designAt()), run, delivery, failure)
	designError(t, err, nil)
	return run
}

func readyDraft(t *testing.T, s *Store) int64 {
	ctx, at := context.Background(), designAt()
	chat, turn := newDesignChat(t, s, "Ready chat", at)
	designError(t, s.AnswerDesignTurn(ctx, turn, 17, "answer", DesignTurnMeta{}, at), nil)
	id, _, err := s.seedDesignDraft(ctx, chat, "", []byte(readyCard), at)
	designError(t, err, nil)
	if id != "D-1" {
		t.Fatalf("first draft id = %q, want D-1", id)
	}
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
			expected := DesignReadyDraft{ChatID: chat, ChatTitle: "Ready chat", ID: "D-1", Title: "Ready design", Revision: 1, PassRun: run}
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
				_, _, err := s.RegisterReadyDesign(ctx, chat, "D-1", revision, at)
				designError(t, err, ErrDesignNotReady)
			}
		})
	}
}

func changeReadyDraft(t *testing.T, s *Store, chat int64, mode string) {
	ctx, at := context.Background(), designAt()
	switch mode {
	case "changed":
		_, _, err := s.seedDesignDraft(ctx, chat, "D-1", []byte(readyCard), at)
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
		_, _, err := s.RegisterReadyDesign(ctx, chat, "D-1", 1, at)
		designError(t, err, nil)
	case "registering":
		_, err := s.db.Exec(`UPDATE design_chats SET registering_turn_id=1 WHERE id=?`, chat)
		designError(t, err, nil)
	case "other-draft":
		other := fieldRun(t, s, "design_review", `{"draft":"D-2","revision":1,"review":{"verdict":"changes_requested"}}`, false)
		_, err := s.db.Exec(`INSERT INTO design_turns(chat_id,kind,text,created_at,run_id,delivery) VALUES(?,'review','other',?,?,'done')`, chat, timestamp(at), other)
		designError(t, err, nil)
	}
}

func checkReadyRegistration(t *testing.T, s *Store, chat, passRun int64) {
	ctx, at := context.Background(), designAt()
	// Set before any refused call, so a refusal that wrote the turn would leave the wrong notice.
	readyNotice := "r1은 등록 준비가 됐습니다. 등록 요청 전에는 등록하지 않습니다."
	_, err := s.db.Exec(`UPDATE design_turns SET notice=?,unread=0 WHERE chat_id=? AND kind='review' AND run_id=?`, readyNotice, chat, passRun)
	designError(t, err, nil)
	_, _, err = s.RegisterReadyDesign(ctx, chat, "D-1", 2, at)
	designError(t, err, ErrDesignDraftChanged)
	_, _, err = s.RegisterReadyDesign(ctx, chat+100, "D-1", 1, at)
	designError(t, err, sql.ErrNoRows)
	if notice := turnNotice(t, s, chat, passRun); notice != readyNotice {
		t.Fatalf("notice after refused registration = %q", notice)
	}
	goalID, card, err := s.RegisterReadyDesign(ctx, chat, "D-1", 1, at)
	designError(t, err, nil)
	parsedGoal, parsedTasks, _, parseErr := graph.ParseGoalSpec(card)
	if goalID != "G-1" || parseErr != nil || parsedGoal.ID != "G-1" || len(parsedTasks) != 1 || parsedTasks[0].ID != "T-1" {
		t.Fatal(goalID, string(card), parseErr)
	}
	var title string
	designError(t, s.db.QueryRow(`SELECT title FROM goals WHERE id='G-1'`).Scan(&title), nil)
	if title != "Ready design" {
		t.Fatal(title)
	}
	var answer, notice string
	var unread int
	designError(t, s.db.QueryRow(`SELECT answer,notice,unread FROM design_turns WHERE chat_id=? AND kind='review' AND run_id=?`, chat, passRun).Scan(&answer, &notice, &unread), nil)
	if answer != "PASS" || notice != "Goal G-1를 등록했습니다. 바로 시작합니다. [Goal 확인](/projects)." || unread != 0 {
		t.Fatalf("answer=%q notice=%q unread=%d", answer, notice, unread)
	}
	_, _, err = s.RegisterReadyDesign(ctx, chat, "D-1", 1, at)
	designError(t, err, ErrDesignNotReady)
	if notice := turnNotice(t, s, chat, passRun); notice != "Goal G-1를 등록했습니다. 바로 시작합니다. [Goal 확인](/projects)." {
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
	_, err = s.db.Exec(`UPDATE design_drafts SET registered_run=? WHERE chat_id=? AND id='D-1'`, first, chat)
	designError(t, err, nil)
	for _, revision := range []int64{1, 2} {
		run := draftPass(t, s, chat, revision, "pass", "done", "")
		tx, err := s.db.Begin()
		designError(t, err, nil)
		goalID, _, err := writeDesignGoal(context.Background(), tx, chat, []byte(readyCard))
		designError(t, err, nil)
		if goalID != "G-1" {
			t.Fatalf("goalID = %q", goalID)
		}
		_, err = tx.Exec(`UPDATE design_drafts SET registered_run=? WHERE chat_id=? AND id='D-1'`, run, chat)
		if revision == 1 {
			if err == nil || !strings.Contains(err.Error(), ErrDesignAlreadyRegistered.Error()) {
				t.Fatalf("duplicate update: %v", err)
			}
			designError(t, tx.Rollback(), nil)
			designError(t, s.db.QueryRow(`SELECT count(*) FROM goals WHERE id='G-1'`).Scan(&count), nil)
			if count != 0 {
				t.Fatal("Goal write survived aborted transaction")
			}
			c, _ := readDesignChat(t, s, chat)
			if c.GoalID != "" {
				t.Fatalf("Goal room link survived aborted transaction: %+v", c)
			}
		} else {
			designError(t, err, nil)
			designError(t, tx.Commit(), nil)
		}
	}
}

func checkDesignDraftCrossChatUpdate(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	b, turn := newDesignChat(t, s, "B", at)
	designError(t, s.AnswerDesignTurn(ctx, turn, 17, "answer", DesignTurnMeta{}, at), nil)
	bDraft, first := passDraftCard(t, s, b, "", "", "B1", "", 1)
	goalID, _, err := s.RegisterReadyDesign(ctx, b, bDraft, 1, at)
	designError(t, err, nil)
	if goalID != "G-1" {
		t.Fatalf("goalID = %q", goalID)
	}
	original, err := s.Task(ctx, graph.TaskRef{GoalID: "G-1", ID: "T-1"})
	designError(t, err, nil)
	passDraftCard(t, s, b, bDraft, "G-1", "B2", "T-1", 2)
	bDrafts, err := s.DesignDrafts(ctx, b)
	designError(t, err, nil)
	if len(bDrafts) != 1 || bDrafts[0].ID != "D-1" || bDrafts[0].Revision != 2 || bDrafts[0].GoalID != "G-1" || bDrafts[0].RegisteredRun != first {
		t.Fatalf("B before update: %+v", bDrafts)
	}
	bChat, bTurns := readDesignChat(t, s, b)
	assertGoalRoom(t, bChat, "G-1", "B1")
	a, turn := newDesignChat(t, s, "A", at)
	designError(t, s.AnswerDesignTurn(ctx, turn, 17, "answer", DesignTurnMeta{}, at), nil)
	aDraft, aPass := passDraftCard(t, s, a, "", "G-1", "A", "", 1)
	_, _, err = s.RegisterReadyDesign(ctx, a, aDraft, 1, at)
	designError(t, err, nil)
	goal, err := s.Goal(ctx, "G-1")
	designError(t, err, nil)
	tasks, err := s.Tasks(ctx, "G-1")
	designError(t, err, nil)
	if goal.Title != "A" || len(tasks) != 3 || !reflect.DeepEqual(tasks[0], original) || tasks[1].ID != "T-2" || tasks[2].ID != "T-3" || !tasks[2].GoalReview {
		t.Fatalf("cross-chat Goal: %+v, tasks: %+v", goal, tasks)
	}
	bChat.Title = fmt.Sprintf("G-%d · A", bChat.GoalSeq)
	bChat.GoalTitle = "A"
	checkDraftChatUnchanged(t, s, b, bDrafts, bChat, bTurns)
	assertCrossChatDraftA(t, s, a, aPass)
	checkEarlierDraftPass(t, s, a, b, bDraft, tasks)
	checkCrossChatDraftRefusals(t, s, a)
}

func assertCrossChatDraftA(t *testing.T, s *Store, a, aPass int64) {
	aChat, _ := readDesignChat(t, s, a)
	if aChat.GoalID != "" {
		t.Fatal("update from another chat claimed the Goal room", aChat)
	}
	aDrafts, err := s.DesignDrafts(context.Background(), a)
	designError(t, err, nil)
	if len(aDrafts) != 1 || aDrafts[0].GoalID != "G-1" || aDrafts[0].RegisteredRun != aPass {
		t.Fatalf("A registration: %+v", aDrafts)
	}
}

func assertGoalRoom(t *testing.T, c DesignChat, goal, title string) {
	t.Helper()
	if c.GoalID != goal || c.GoalSeq == 0 || c.Title != fmt.Sprintf("G-%d · %s", c.GoalSeq, title) {
		t.Fatal("registration did not link its chat", c)
	}
}

func checkDesignDraftGoalRoom(t *testing.T) {
	s := newStore(t)
	ctx, at := t.Context(), designAt()
	b := readyDraft(t, s)
	draftPass(t, s, b, 1, "pass", "done", "")
	_, _, err := s.RegisterReadyDesign(ctx, b, "D-1", 1, at)
	designError(t, err, nil)
	secondDraft, _ := passDraftCard(t, s, b, "", "", "Second", "", 1)
	_, _, err = s.RegisterReadyDesign(ctx, b, secondDraft, 1, at)
	designError(t, err, nil)
	addGoalText(t, s, seqGoal("from-cli", "work"))
	a := readyDraft(t, s)
	for _, target := range []struct{ goal, task string }{{"G-2", "T-2"}, {"G-3", "T-3"}} {
		draftID, _ := passDraftCard(t, s, a, "", target.goal, "Updated", target.task, 1)
		_, _, err = s.RegisterReadyDesign(ctx, a, draftID, 1, at)
		designError(t, err, nil)
	}
	first, _ := readDesignChat(t, s, b)
	second, _ := readDesignChat(t, s, a)
	if first.GoalID != "G-1" || second.GoalID != "" {
		t.Fatal("second registration or existing Goal update changed room links", first, second)
	}
	input, err := s.AcceptDesignTurn(ctx, 0, DesignTurnInput{GoalID: "G-2", Text: "open"}, at)
	designError(t, err, nil)
	if input.ChatID == a || input.ChatID == b {
		t.Fatal("first use did not make an independent room for second Goal", input)
	}
	ref := graph.TaskRef{GoalID: "G-1", ID: "T-1"}
	question := goalRoomQuestion(t, s, ref)
	chat, turn, err := s.CompleteTaskQuestion(ctx, ref, question, "", "sandbox", taskQuestionBody, at)
	designError(t, err, nil)
	if chat != b || turn == 0 {
		t.Fatal("first Task question did not join the registration conversation", chat, turn)
	}
}

func checkEarlierDraftPass(t *testing.T, s *Store, a, b int64, bDraft string, tasks []graph.Task) {
	ctx, at := context.Background(), designAt()
	aDrafts, err := s.DesignDrafts(ctx, a)
	designError(t, err, nil)
	aChat, aTurns := readDesignChat(t, s, a)
	_, _, err = s.RegisterReadyDesign(ctx, b, bDraft, 2, at)
	designError(t, err, nil)
	goal, err := s.Goal(ctx, "G-1")
	designError(t, err, nil)
	after, err := s.Tasks(ctx, "G-1")
	designError(t, err, nil)
	if goal.Title != "B2" || !reflect.DeepEqual(after, tasks) {
		t.Fatalf("earlier PASS registered last: %+v, tasks: %+v", goal, after)
	}
	checkDraftChatUnchanged(t, s, a, aDrafts, aChat, aTurns)
	_, _, err = s.RegisterReadyDesign(ctx, b, bDraft, 2, at)
	designError(t, err, ErrDesignNotReady)
	unchanged, err := s.Goal(ctx, "G-1")
	designError(t, err, nil)
	if !reflect.DeepEqual(unchanged, goal) {
		t.Fatalf("duplicate registration changed Goal: %+v", unchanged)
	}
}

func passDraftCard(t *testing.T, s *Store, chat int64, draftID, goalID, title, task string, want int64) (string, int64) {
	ctx, at := context.Background(), designAt()
	goalField := ""
	if goalID != "" {
		goalField = fmt.Sprintf(`"id":%q,`, goalID)
	}
	taskField := ""
	if task != "" {
		taskField = fmt.Sprintf(`"id":%q,`, task)
	}
	card := fmt.Sprintf(`{%s"title":%q,"spec":"Goal spec","tasks":[{%s"title":"Task","spec":"Task spec","touches":["sample.go"],"allowed":["sample.go"]}]}`, goalField, title, taskField)
	id, revision, err := s.seedDesignDraft(ctx, chat, draftID, []byte(card), at)
	designError(t, err, nil)
	if revision != want {
		t.Fatalf("revision = %d, want %d", revision, want)
	}
	result := fmt.Sprintf(`{"draft":%q,"revision":%d,"review":{"verdict":"pass"}}`, id, revision)
	run := fieldRun(t, s, "design_review", result, false)
	_, err = s.db.Exec(`INSERT INTO design_turns(chat_id,kind,text,created_at,run_id,answer,delivery) VALUES(?,'review','review',?,?,'PASS','done')`, chat, timestamp(at), run)
	designError(t, err, nil)
	return id, run
}

func checkDraftChatUnchanged(t *testing.T, s *Store, chat int64, drafts []DesignDraft, before DesignChat, turns []DesignTurn) {
	after, err := s.DesignDrafts(context.Background(), chat)
	designError(t, err, nil)
	c, ts := readDesignChat(t, s, chat)
	if !reflect.DeepEqual(after, drafts) || !reflect.DeepEqual(c, before) || !reflect.DeepEqual(ts, turns) {
		t.Fatalf("other chat changed: drafts=%+v chat=%+v turns=%+v", after, c, ts)
	}
}

func checkCrossChatDraftRefusals(t *testing.T, s *Store, chat int64) {
	ctx, at := context.Background(), designAt()
	addGoalText(t, s, seqGoal("h", "work"))
	designError(t, completeGoal(t, s, "G-2"), nil)
	// Keep the comparison Goal unfinished so DesignGoalUpdatable, not completion, must refuse it.
	designError(t, s.AddGoal(ctx, graph.Goal{Title: "Compare", Spec: "Compare", Compare: true}, []graph.Task{{Title: "Work", Spec: "Work", Status: graph.ReadyStatus, Touches: []string{"sample.go"}, Allowed: []string{"sample.go"}}}, nil), nil)
	for _, target := range []struct{ goal, task string }{{"G-2", "T-4"}, {"G-3", "T-5"}} {
		id := target.goal
		draftID, _ := passDraftCard(t, s, chat, "", id, "replacement", target.task, 1)
		before, err := s.Goal(ctx, id)
		designError(t, err, nil)
		tasks, err := s.Tasks(ctx, id)
		designError(t, err, nil)
		drafts, err := s.DesignDrafts(ctx, chat)
		designError(t, err, nil)
		_, _, err = s.RegisterReadyDesign(ctx, chat, draftID, 1, at)
		if err == nil {
			t.Fatalf("registered %s", id)
		}
		if id == "G-2" {
			var spec *graph.SpecError
			if !errors.As(err, &spec) || spec.Rule != "goal_completed" {
				t.Fatalf("completed Goal error: %v", err)
			}
		}
		after, err := s.Goal(ctx, id)
		designError(t, err, nil)
		afterTasks, err := s.Tasks(ctx, id)
		designError(t, err, nil)
		afterDrafts, err := s.DesignDrafts(ctx, chat)
		designError(t, err, nil)
		var goal string
		var registered sql.NullInt64
		designError(t, s.db.QueryRow(`SELECT COALESCE(goal_id,''),registered_run FROM design_drafts WHERE chat_id=? AND id=?`, chat, draftID).Scan(&goal, &registered), nil)
		if !reflect.DeepEqual(after, before) || !reflect.DeepEqual(afterTasks, tasks) || !reflect.DeepEqual(afterDrafts, drafts) || goal != "" || registered.Valid {
			t.Fatalf("refusal changed %s: Goal=%+v Tasks=%+v drafts=%+v link=%s run=%+v", id, after, afterTasks, afterDrafts, goal, registered)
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
				if _, err := s.db.Exec(`UPDATE design_drafts SET registered_run=? WHERE chat_id=? AND id='D-1'`, run, chat); err == nil {
					t.Fatal("foreign key allowed absent registered_run")
				}
				_, err := s.db.Exec(`PRAGMA foreign_keys=OFF`)
				designError(t, err, nil)
				_, err = s.db.Exec(`UPDATE design_drafts SET registered_run=? WHERE chat_id=? AND id='D-1'`, run, chat)
				designError(t, err, nil)
				_, err = s.db.Exec(`PRAGMA foreign_keys=ON`)
				designError(t, err, nil)
			} else {
				_, err := s.db.Exec(`UPDATE design_drafts SET registered_run=? WHERE chat_id=? AND id='D-1'`, run, chat)
				designError(t, err, nil)
			}
			_, _, err := s.seedDesignDraft(ctx, chat, "D-1", []byte(readyCard), at)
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
				_, _, err = s.RegisterReadyDesign(ctx, chat, "D-1", 2, at)
				designError(t, err, nil)
			} else {
				if draftErr == nil || readyErr == nil {
					t.Fatalf("unreadable registration: drafts=%v ready=%v", draftErr, readyErr)
				}
				if _, _, err = s.RegisterReadyDesign(ctx, chat, "D-1", 2, at); err == nil {
					t.Fatal("registered with unreadable registration result")
				}
			}
		})
	}
}

func draftStalledReview(t *testing.T, s *Store, chat, revision int64, verdict, delivery, failure string, stalled bool, chains []string, at time.Time) (int64, int64) {
	t.Helper()
	payload := map[string]any{
		"draft":    "D-1",
		"revision": revision,
		"review":   map[string]any{"verdict": verdict},
		"stalled":  stalled,
	}
	if len(chains) > 0 {
		payload["stalled_chains"] = chains
	}
	raw, err := json.Marshal(payload)
	designError(t, err, nil)
	run := fieldRun(t, s, "design_review", string(raw), false)
	res, err := s.db.Exec(`INSERT INTO design_turns(chat_id,kind,text,created_at,run_id,answer,answered_at,delivery,error) VALUES(?,'review','review',?,?,'changes',?,?,?)`, chat, timestamp(at), run, timestamp(at), delivery, failure)
	designError(t, err, nil)
	turn, err := res.LastInsertId()
	designError(t, err, nil)
	return turn, run
}

func TestDesignStalled(t *testing.T) {
	defaultChains := []string{"r1-1 → r2-1 → r3-1"}
	cases := []struct {
		name string
		want bool
		act  func(*testing.T, *Store, int64, time.Time)
	}{
		{"stalled", true, nil},
		{"changes_requested", false, func(t *testing.T, s *Store, chat int64, at time.Time) {
			draftStalledReview(t, s, chat, 1, "changes_requested", "done", "", false, nil, at)
		}},
		{"pass_with_stalled", false, func(t *testing.T, s *Store, chat int64, at time.Time) {
			draftStalledReview(t, s, chat, 1, "pass", "done", "", true, defaultChains, at)
		}},
		{"unfinished", false, func(t *testing.T, s *Store, chat int64, at time.Time) {
			draftStalledReview(t, s, chat, 1, "changes_requested", "running", "", true, defaultChains, at)
		}},
		{"steered", false, func(t *testing.T, s *Store, chat int64, at time.Time) {
			draftStalledReview(t, s, chat, 1, "changes_requested", "steered", "", true, defaultChains, at)
		}},
		{"failed", false, func(t *testing.T, s *Store, chat int64, at time.Time) {
			draftStalledReview(t, s, chat, 1, "changes_requested", "done", "stopped", true, defaultChains, at)
		}},
		{"revision_advanced", false, func(t *testing.T, s *Store, chat int64, at time.Time) {
			_, _, err := s.seedDesignDraft(t.Context(), chat, "D-1", []byte(readyCard), at)
			designError(t, err, nil)
		}},
		{"cancelled_user", true, func(t *testing.T, s *Store, chat int64, at time.Time) {
			_, err := s.db.Exec(`INSERT INTO design_turns(chat_id,kind,text,created_at,delivery) VALUES(?,'','cancelled msg',?,'cancelled')`, chat, timestamp(at))
			designError(t, err, nil)
		}},
		{"task_question", true, func(t *testing.T, s *Store, chat int64, at time.Time) {
			_, err := s.db.Exec(`INSERT INTO design_turns(chat_id,kind,text,created_at,delivery) VALUES(?,'task_question','question',?,'done')`, chat, timestamp(at))
			designError(t, err, nil)
		}},
		{"compact", true, func(t *testing.T, s *Store, chat int64, at time.Time) {
			_, err := s.db.Exec(`INSERT INTO design_turns(chat_id,kind,text,created_at,delivery) VALUES(?,'compact','compact',?,'done')`, chat, timestamp(at))
			designError(t, err, nil)
		}},
		{"user_input", false, func(t *testing.T, s *Store, chat int64, at time.Time) {
			_, err := s.AcceptDesignTurn(t.Context(), chat, DesignTurnInput{Text: "continue"}, at)
			designError(t, err, nil)
		}},
		{"choice_answer", false, func(t *testing.T, s *Store, chat int64, at time.Time) {
			_, err := s.db.Exec(`INSERT INTO design_turns(chat_id,kind,text,created_at,delivery) VALUES(?,'answer','answer',?,'ready')`, chat, timestamp(at))
			designError(t, err, nil)
		}},
		{"revise", false, func(t *testing.T, s *Store, chat int64, at time.Time) {
			_, err := s.db.Exec(`INSERT INTO design_turns(chat_id,kind,text,created_at,delivery) VALUES(?,'revise','revise',?,'ready')`, chat, timestamp(at))
			designError(t, err, nil)
		}},
		{"review", false, func(t *testing.T, s *Store, chat int64, at time.Time) {
			_, err := s.db.Exec(`INSERT INTO design_turns(chat_id,kind,text,created_at,delivery) VALUES(?,'review','review',?,'ready')`, chat, timestamp(at))
			designError(t, err, nil)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newStore(t)
			at := designAt().Add(time.Minute)
			chat := readyDraft(t, s)
			turn, _ := draftStalledReview(t, s, chat, 1, "changes_requested", "done", "", true, defaultChains, at)
			if tc.act != nil {
				tc.act(t, s, chat, at.Add(time.Minute))
			}
			got, err := s.DesignStalled(t.Context())
			designError(t, err, nil)
			if (len(got) == 1) != tc.want {
				t.Fatalf("stalled = %+v; want present=%t", got, tc.want)
			}
			want := DesignStalledDraft{ChatID: chat, ChatTitle: "Ready chat", Revision: 1, TurnID: turn, Chains: defaultChains, AnsweredAt: at}
			if tc.want && !reflect.DeepEqual(got[0], want) {
				t.Fatalf("stalled[0] = %+v; want %+v", got[0], want)
			}
		})
	}
	t.Run("goal_room_title", checkDesignStalledGoalRoomTitle)
}

func checkDesignStalledGoalRoomTitle(t *testing.T) {
	s := newStore(t)
	at := designAt().Add(2 * time.Minute)
	addGoalText(t, s, seqGoal("Linked Goal", "work"))
	linked := readyDraft(t, s)
	_, err := s.db.Exec(`UPDATE design_chats SET goal_id='G-1',title='Stale chat title' WHERE id=?`, linked)
	designError(t, err, nil)
	linkedChains := []string{"r1-1 → r2-1 → r3-1"}
	linkedTurn, _ := draftStalledReview(t, s, linked, 1, "changes_requested", "done", "", true, linkedChains, at)
	unlinked := readyDraft(t, s)
	unlinkedChains := []string{"r1-2 → r2-1 → r3-1", "r1-3 → r2-2 → r3-2"}
	unlinkedTurn, _ := draftStalledReview(t, s, unlinked, 1, "changes_requested", "done", "", true, unlinkedChains, at.Add(time.Minute))
	got, err := s.DesignStalled(t.Context())
	designError(t, err, nil)
	want := []DesignStalledDraft{
		{ChatID: linked, ChatTitle: "G-1 · Linked Goal", Revision: 1, TurnID: linkedTurn, Chains: linkedChains, AnsweredAt: at},
		{ChatID: unlinked, ChatTitle: "Ready chat", Revision: 1, TurnID: unlinkedTurn, Chains: unlinkedChains, AnsweredAt: at.Add(time.Minute)},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("stalled = %+v; want %+v", got, want)
	}
}
