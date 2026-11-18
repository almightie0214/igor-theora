package store

import (
	"context"
	"database/sql"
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
	t.Run("RegisterOnce", checkDesignDraftRegisterOnce)
	t.Run("RegisteredRevision", checkDesignDraftRegisteredRevision)
	t.Run("CrossChatUpdate", checkDesignDraftCrossChatUpdate)
	t.Run("GoalRoomRegistration", checkDesignDraftGoalRoom)
	t.Run("DependencyLists", checkDesignDraftDependencyLists)
	t.Run("RelatedGoals", checkRelatedDrafts)
	t.Run("RegisterClosesCards", checkRegisterClosesCards)
}

func checkDesignDraftDependencyLists(t *testing.T) {
	for _, row := range []struct {
		name, field string
		want        []string
	}{
		{"omitted", "", []string{"a", "b"}},
		{"empty", `,"deps":[]`, []string{"a", "b"}},
		{"nonempty", `,"deps":["b","other/t"]`, []string{"b", "other/t"}},
	} {
		t.Run(row.name, func(t *testing.T) {
			s := newStore(t)
			ctx, at := context.Background(), designAt()
			addGoalText(t, s, `{"id":"other","title":"Other","spec":"s","tasks":[{"id":"t","title":"T","spec":"s","touches":["core/"]}]}`)
			base := strings.Replace(readyCard, `"touches":["sample.go"]`, `"deps":["a","b"],"touches":["sample.go"]`, 1)
			base = strings.TrimSuffix(base, "]}") + `,{"id":"a","title":"A","spec":"s","touches":["core/"]},{"id":"b","title":"B","spec":"s","touches":["core/"]}]}`
			addGoalText(t, s, base)
			chat := readyDraft(t, s)
			card := strings.Replace(readyCard, `"title":"Work"`, `"title":"Work"`+row.field, 1)
			card = strings.TrimSuffix(card, "]}") + `,{"id":"b","title":"B","spec":"s","touches":["core/"]}]}`
			revision, err := s.seedDesignDraft(ctx, chat, "ready", []byte(card), at)
			designError(t, err, nil)
			draftPass(t, s, chat, revision, "pass", "done", "")
			_, err = s.RegisterReadyDesign(ctx, chat, "ready", revision, at)
			designError(t, err, nil)
			tx, err := s.db.BeginTx(ctx, nil)
			designError(t, err, nil)
			deps, err := readGoalDeps(ctx, tx, "ready")
			designError(t, err, nil)
			designError(t, tx.Rollback(), nil)
			if !samePrefixes(deps["work"], row.want) || !reflect.DeepEqual(deps["goal-review"], []string{"a", "b", "work"}) {
				t.Fatalf("registered deps: %v; want work=%v and omitted review intact", deps, row.want)
			}
		})
	}
}

func checkRegisterClosesCards(t *testing.T) {
	s := newStore(t)
	ctx, at := t.Context(), designAt()
	chat, source, _ := registerChoiceSource(t, s)
	otherChat, otherSource, _ := registerChoiceSource(t, s)
	otherRun := fieldRun(t, s, "design_review", `{"goal":"another","revision":1,"review":{"verdict":"pass"}}`, false)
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
	_, err := s.RegisterReadyDesign(ctx, chat, "ready", 1, at.Add(time.Minute))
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
		id   string
		want int64
	}{{"first", 1}, {"second", 1}, {"first", 2}, {"first", 3}} {
		revision, err := s.seedDesignDraft(ctx, chat, tc.id, []byte(`{"title":"`+tc.id+` draft","id":"`+tc.id+`"}`), at)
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
	if _, err := s.db.Exec(`UPDATE design_drafts SET goal_id='registered' WHERE chat_id=? AND id='first'`, chat); err != nil {
		t.Fatal(err)
	}
	revision, err := s.seedDesignDraft(ctx, chat, "first", []byte(`{"title":"edited"}`), at)
	designError(t, err, nil)
	drafts, err = s.DesignDrafts(ctx, chat)
	designError(t, err, nil)
	if revision != 4 || drafts[0].GoalID != "registered" || drafts[1].GoalID != "" || string(drafts[0].Body) != `{"title":"edited"}` {
		t.Fatalf("draft links = %+v", drafts)
	}
}

func checkDesignDraftAfterRegistration(t *testing.T, s *Store, chat int64, at time.Time) {
	ctx := context.Background()
	if _, err := s.db.Exec(`UPDATE design_chats SET goal_id='goal-of-chat',draft='',registering_revision=2,registering_turn_id=1 WHERE id=?`, chat); err != nil {
		t.Fatal(err)
	}
	turn, err := s.AcceptDesignTurn(ctx, chat, DesignTurnInput{Text: "after registration"}, at)
	designError(t, err, nil)
	revision, err := s.seedDesignDraft(ctx, chat, "first", []byte(`{"title":"after"}`), at)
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
	_, err := s.seedDesignDraft(ctx, chat, "ready", []byte(readyCard), at)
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
		_, err := s.seedDesignDraft(ctx, chat, "ready", []byte(readyCard), at)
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
	// Set before any refused call, so a refusal that wrote the turn would leave the wrong notice.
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
	var answer, notice string
	var unread int
	designError(t, s.db.QueryRow(`SELECT answer,notice,unread FROM design_turns WHERE chat_id=? AND kind='review' AND run_id=?`, chat, passRun).Scan(&answer, &notice, &unread), nil)
	if answer != "PASS" || notice != "Goal ready를 등록했습니다. 바로 시작합니다. [Goal 확인](/projects)." || unread != 0 {
		t.Fatalf("answer=%q notice=%q unread=%d", answer, notice, unread)
	}
	_, err = s.RegisterReadyDesign(ctx, chat, "ready", 1, at)
	designError(t, err, ErrDesignNotReady)
	if notice := turnNotice(t, s, chat, passRun); notice != "Goal ready를 등록했습니다. 바로 시작합니다. [Goal 확인](/projects)." {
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
	_, err = s.db.Exec(`UPDATE design_drafts SET registered_run=? WHERE chat_id=? AND id='ready'`, first, chat)
	designError(t, err, nil)
	for _, revision := range []int64{1, 2} {
		run := draftPass(t, s, chat, revision, "pass", "done", "")
		tx, err := s.db.Begin()
		designError(t, err, nil)
		designError(t, writeDesignGoal(context.Background(), tx, chat, []byte(readyCard)), nil)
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
	first := passDraftCard(t, s, b, "g", "B1", "a", 1)
	_, err := s.RegisterReadyDesign(ctx, b, "g", 1, at)
	designError(t, err, nil)
	original, err := s.Task(ctx, graph.TaskRef{GoalID: "g", ID: "a"})
	designError(t, err, nil)
	passDraftCard(t, s, b, "g", "B2", "a", 2)
	bDrafts, err := s.DesignDrafts(ctx, b)
	designError(t, err, nil)
	if len(bDrafts) != 1 || bDrafts[0].Revision != 2 || bDrafts[0].GoalID != "g" || bDrafts[0].RegisteredRun != first {
		t.Fatalf("B before update: %+v", bDrafts)
	}
	bChat, bTurns := readDesignChat(t, s, b)
	assertGoalRoom(t, bChat, "g", "B1")
	a, turn := newDesignChat(t, s, "A", at)
	designError(t, s.AnswerDesignTurn(ctx, turn, 17, "answer", DesignTurnMeta{}, at), nil)
	aPass := passDraftCard(t, s, a, "g", "A", "b", 1)
	_, err = s.RegisterReadyDesign(ctx, a, "g", 1, at)
	designError(t, err, nil)
	goal, err := s.Goal(ctx, "g")
	designError(t, err, nil)
	tasks, err := s.Tasks(ctx, "g")
	designError(t, err, nil)
	if goal.Title != "A" || len(tasks) != 3 || !reflect.DeepEqual(tasks[0], original) || tasks[1].ID != "b" || tasks[2].ID != "goal-review" {
		t.Fatalf("cross-chat Goal: %+v, tasks: %+v", goal, tasks)
	}
	bChat.Title = fmt.Sprintf("G-%d · A", bChat.GoalSeq)
	checkDraftChatUnchanged(t, s, b, bDrafts, bChat, bTurns)
	aChat, _ := readDesignChat(t, s, a)
	if aChat.GoalID != "" {
		t.Fatal("update from another chat claimed the Goal room", aChat)
	}
	aDrafts, err := s.DesignDrafts(ctx, a)
	designError(t, err, nil)
	if len(aDrafts) != 1 || aDrafts[0].GoalID != "g" || aDrafts[0].RegisteredRun != aPass {
		t.Fatalf("A registration: %+v", aDrafts)
	}
	checkEarlierDraftPass(t, s, a, b, tasks)
	checkCrossChatDraftRefusals(t, s, a)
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
	_, err := s.RegisterReadyDesign(ctx, b, "ready", 1, at)
	designError(t, err, nil)
	passDraftCard(t, s, b, "second", "Second", "work", 1)
	_, err = s.RegisterReadyDesign(ctx, b, "second", 1, at)
	designError(t, err, nil)
	addGoalText(t, s, seqGoal("from-cli", "work"))
	a := readyDraft(t, s)
	for _, id := range []string{"second", "from-cli"} {
		passDraftCard(t, s, a, id, "Updated", "work", 1)
		_, err = s.RegisterReadyDesign(ctx, a, id, 1, at)
		designError(t, err, nil)
	}
	first, _ := readDesignChat(t, s, b)
	second, _ := readDesignChat(t, s, a)
	if first.GoalID != "ready" || second.GoalID != "" {
		t.Fatal("second registration or existing Goal update changed room links", first, second)
	}
	input, err := s.AcceptDesignTurn(ctx, 0, DesignTurnInput{GoalID: "second", Text: "open"}, at)
	designError(t, err, nil)
	if input.ChatID == a || input.ChatID == b {
		t.Fatal("first use did not make an independent room for second Goal", input)
	}
	ref := graph.TaskRef{GoalID: "ready", ID: "work"}
	question := goalRoomQuestion(t, s, ref)
	chat, turn, err := s.CompleteTaskQuestion(ctx, ref, question, "", "sandbox", taskQuestionBody, at)
	designError(t, err, nil)
	if chat != b || turn == 0 {
		t.Fatal("first Task question did not join the registration conversation", chat, turn)
	}
}

func checkEarlierDraftPass(t *testing.T, s *Store, a, b int64, tasks []graph.Task) {
	ctx, at := context.Background(), designAt()
	aDrafts, err := s.DesignDrafts(ctx, a)
	designError(t, err, nil)
	aChat, aTurns := readDesignChat(t, s, a)
	_, err = s.RegisterReadyDesign(ctx, b, "g", 2, at)
	designError(t, err, nil)
	goal, err := s.Goal(ctx, "g")
	designError(t, err, nil)
	after, err := s.Tasks(ctx, "g")
	designError(t, err, nil)
	if goal.Title != "B2" || !reflect.DeepEqual(after, tasks) {
		t.Fatalf("earlier PASS registered last: %+v, tasks: %+v", goal, after)
	}
	checkDraftChatUnchanged(t, s, a, aDrafts, aChat, aTurns)
	_, err = s.RegisterReadyDesign(ctx, b, "g", 2, at)
	designError(t, err, ErrDesignNotReady)
	unchanged, err := s.Goal(ctx, "g")
	designError(t, err, nil)
	if !reflect.DeepEqual(unchanged, goal) {
		t.Fatalf("duplicate registration changed Goal: %+v", unchanged)
	}
}

func passDraftCard(t *testing.T, s *Store, chat int64, id, title, task string, want int64) int64 {
	ctx, at := context.Background(), designAt()
	card := fmt.Sprintf(`{"id":%q,"title":%q,"spec":"Goal spec","tasks":[{"id":%q,"title":"Task","spec":"Task spec","touches":["sample.go"],"allowed":["sample.go"]}]}`, id, title, task)
	revision, err := s.seedDesignDraft(ctx, chat, id, []byte(card), at)
	designError(t, err, nil)
	if revision != want {
		t.Fatalf("revision = %d, want %d", revision, want)
	}
	result := fmt.Sprintf(`{"goal":%q,"revision":%d,"review":{"verdict":"pass"}}`, id, revision)
	run := fieldRun(t, s, "design_review", result, false)
	_, err = s.db.Exec(`INSERT INTO design_turns(chat_id,kind,text,created_at,run_id,answer,delivery) VALUES(?,'review','review',?,?,'PASS','done')`, chat, timestamp(at), run)
	designError(t, err, nil)
	return run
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
	designError(t, completeGoal(t, s, "h"), nil)
	// Keep the reserved Goal unfinished so the prefix guard, not completion, must refuse it.
	_, err := s.db.Exec(`UPDATE tasks SET status='ready',blocked_reason=NULL,touches='["sample.go"]',allowed='["sample.go"]' WHERE goal_id=?`, DesignGoal)
	designError(t, err, nil)
	for _, id := range []string{"h", DesignGoal} {
		passDraftCard(t, s, chat, id, "replacement", "work", 1)
		before, err := s.Goal(ctx, id)
		designError(t, err, nil)
		tasks, err := s.Tasks(ctx, id)
		designError(t, err, nil)
		drafts, err := s.DesignDrafts(ctx, chat)
		designError(t, err, nil)
		_, err = s.RegisterReadyDesign(ctx, chat, id, 1, at)
		if err == nil {
			t.Fatalf("registered %s", id)
		}
		if id == "h" {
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
		designError(t, s.db.QueryRow(`SELECT COALESCE(goal_id,''),registered_run FROM design_drafts WHERE chat_id=? AND id=?`, chat, id).Scan(&goal, &registered), nil)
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
			}
			_, err := s.db.Exec(`UPDATE design_drafts SET registered_run=? WHERE chat_id=? AND id='ready'`, run, chat)
			designError(t, err, nil)
			_, err = s.seedDesignDraft(ctx, chat, "ready", []byte(readyCard), at)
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
