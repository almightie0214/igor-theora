package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func caseConsoleHumanQuestions(t *testing.T) {
	testHome(t)
	for _, phase := range []string{"running", "answer_wait", "user_stop"} {
		t.Run(phase, func(t *testing.T) {
			dir, s := projectStore(t)
			ref := seedTask(t, s)
			transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
			question := consoleHumanQuestion(t, s, ref)
			compareSQL(t, compareDB(t, dir), `UPDATE tasks SET execution_selected=1 WHERE goal_id='G-1' AND id='T-1'`)
			consoleQuestionLink(t, s, ref, question)
			if phase != "running" {
				kind := graph.AnswerWaitExpired
				if phase == "user_stop" {
					kind = graph.UserStopped
				}
				transitionTask(t, s, ref, graph.Event{Kind: kind})
			}
			rows := consoleInboxOf(t, s, dir)
			if len(rows) != 1 || rows[0]["kind"] != "human_question" || rows[0]["question_seq"] != float64(question) || rows[0]["chat"] == nil || rows[0]["title"] != "goal" || rows[0]["text"] != nil {
				t.Fatal(rows)
			}
			consoleHumanQuestionAnswer(t, s, dir, ref, rows[0]["key"].(string))
		})
	}
	t.Run("sources", consoleHumanQuestionSources)
	t.Run("question lifetime", consoleQuestionLifetime)
	t.Run("unlinked question", consoleQuestionUnlinked)
	t.Run("existing room missing question", consoleQuestionMissingDisplay)
	t.Run("task detail reads only its question links", consoleQuestionDetailScope)
}

func consoleQuestionMissingDisplay(t *testing.T) {
	dir, s := projectStore(t)
	ref := seedTask(t, s)
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	first := consoleHumanQuestion(t, s, ref)
	chat := consoleQuestionLink(t, s, ref, first)
	question := consoleHumanQuestion(t, s, ref)
	key := fmt.Sprintf("human-question:%d", question)
	h := designFresh(dir, s)
	consoleQuestionProjection(t, h, first, question, float64(chat), nil)
	rows := consoleInboxOf(t, s, dir)
	if len(rows) != 1 {
		t.Fatal(rows)
	}
	for field, want := range (consoleRow{
		"key": key, "question_seq": float64(question), "title": "task", "chat": nil,
		"text": "choose path", "instruction": "select this", "reason": "human only",
	}) {
		if rows[0][field] != want {
			t.Fatal("existing room hid an unshown question", field, rows)
		}
	}
	if rows[0]["run"] == nil {
		t.Fatal("missing question source run", rows)
	}
	if got := consoleQuestionLink(t, s, ref, question); got != chat {
		t.Fatal("question completion changed rooms", got, chat)
	}
	consoleQuestionProjection(t, h, first, question, float64(chat), float64(chat))
	rows = consoleInboxOf(t, s, dir)
	if len(rows) != 1 {
		t.Fatal(rows)
	}
	for field, want := range (consoleRow{
		"key": key, "question_seq": float64(question), "title": "goal", "chat": float64(chat),
		"text": nil, "instruction": nil, "reason": nil, "run": nil,
	}) {
		if rows[0][field] != want {
			t.Fatal("completed question did not replace detail with its link", field, rows)
		}
	}
}

// The detail exposes a link per displayed question; the board row carries only the newest link.
func consoleQuestionProjection(t *testing.T, h http.Handler, first, latest int64, firstChat, latestChat any) {
	t.Helper()
	detail := designRead(t, h, "/api/task/G-1/T-1")
	board := designRead(t, h, "/api/snapshot")["tasks"].([]any)
	if len(board) != 1 {
		t.Fatal(board)
	}
	for _, view := range []struct {
		row       map[string]any
		firstChat any
	}{{detail, firstChat}, {board[0].(map[string]any), nil}} {
		questions := view.row["human_questions"].([]any)
		if len(questions) != 2 {
			t.Fatal(questions)
		}
		a, b := questions[0].(map[string]any), questions[1].(map[string]any)
		if a["seq"] != float64(first) || a["chat"] != view.firstChat || b["seq"] != float64(latest) || b["chat"] != latestChat {
			t.Fatalf("question links = %v; want first %v, latest %v", questions, view.firstChat, latestChat)
		}
	}
}

func consoleQuestionDetailScope(t *testing.T) {
	dir, s := projectStore(t)
	seedTask(t, s)
	otherGoal, otherTasks, err := s.RegisterGoal(t.Context(), graph.Goal{Title: "Other Goal", Spec: "s"}, []graph.Task{{Title: "t", Spec: "s", Touches: []string{"t.txt"}, Status: graph.ReadyStatus}}, nil)
	designOK(t, err)
	ref := graph.TaskRef{GoalID: otherGoal.ID, ID: otherTasks[0].ID}
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	chat := consoleQuestionLink(t, s, ref, consoleHumanQuestion(t, s, ref))
	db := compareDB(t, dir)
	// Tripwire on the room read: Task metadata and question bodies stay readable.
	compareSQL(t, db, `ALTER TABLE design_chats RENAME TO test_chats`)
	compareSQL(t, db, fmt.Sprintf(`CREATE VIEW design_chats AS SELECT id,
	 CASE WHEN id=%d THEN json('unrelated room was read') ELSE goal_id END AS goal_id FROM test_chats`, chat))
	h := designFresh(dir, s)
	got := designRead(t, h, "/api/task/G-1/T-1")
	if len(got["human_questions"].([]any)) != 0 {
		t.Fatal(got)
	}
	// Positive control: the other Goal's Task really reads its own room.
	designStatus(t, projectRequest(h, "GET", "/api/task/"+ref.GoalID+"/"+ref.ID, "", ""), 500, "malformed JSON")
}

func consoleHumanQuestionAnswer(t *testing.T, s *store.Store, dir string, ref graph.TaskRef, key string) {
	before, err := s.Task(t.Context(), ref)
	designOK(t, err)
	h := designFresh(dir, s)
	dismissConsoleKeys(t, h, key)
	after, err := s.Task(t.Context(), ref)
	designOK(t, err)
	open, err := s.HumanQuestions(t.Context(), ref)
	if err != nil || len(open) != 1 || after.Status != before.Status || after.PauseReason != before.PauseReason {
		t.Fatal("dismiss changed question or state", open, after, err)
	}
	if rows := consoleInboxOf(t, s, dir); len(rows) != 0 {
		t.Fatal("dismissed question visible", rows)
	}
	out := projectRequest(h, "POST", "/task/tell", "application/x-www-form-urlencoded", "task=G-1%2FT-1&text=use+this")
	designStatus(t, out, 200, "")
	open, err = s.HumanQuestions(t.Context(), ref)
	if err != nil || len(open) != 0 {
		t.Fatal("tell did not answer dismissed question", open, err)
	}
	after, err = s.Task(t.Context(), ref)
	if err != nil || after.Status != before.Status || after.PauseReason != before.PauseReason {
		t.Fatal("tell changed lifecycle", after, err)
	}
}

func consoleHumanQuestion(t *testing.T, s *store.Store, ref graph.TaskRef) int64 {
	ctx, at := t.Context(), time.Now()
	parent, err := s.StartRun(ctx, store.Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "implement", StartedAt: at})
	designOK(t, err)
	q, err := s.RecordDecisionQuestion(ctx, parent, "ask", "Which choice?", "", 0, at)
	designOK(t, err)
	source, body := q.Seq, q.Payload
	child, err := s.StartAdvisor(ctx, parent, source, "question", body, at)
	designOK(t, err)
	result := fmt.Sprintf(`{"request_id":%d,"verdict":"human","summary":"choose path","instruction":"select this","reason":"human only"}`, source)
	designOK(t, s.FinishAdvisor(ctx, child.ID, "succeeded", "", result, at))
	questions, err := s.HumanQuestions(ctx, ref)
	designOK(t, err)
	for _, q := range questions {
		if q.RunID == child.ID {
			return q.Seq
		}
	}
	t.Fatal("missing human question")
	return 0
}

func consoleHumanQuestionSources(t *testing.T) {
	a, sa := executionTestProject(t)
	b, sb := executionTestProject(t)
	home := filepath.Join(a, "home")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b, Name: "Beta"}})
	var questions [2][3]int64
	for i, s := range []*store.Store{sa, sb} {
		questions[i] = consoleHumanScope(t, s, []string{a, b}[i])
	}
	rowsA, rowsB := consoleInboxOf(t, sa, a), consoleInboxOf(t, sb, b)
	if len(rowsA) != 2 || len(rowsB) != 2 || rowsA[0]["key"] != rowsB[0]["key"] {
		t.Fatal("expected colliding question keys", rowsA, rowsB)
	}
	sources := consoleProjectSources(a).Sources
	h := designFresh(a, sa)
	out := projectRequest(h, "POST", "/task/tell?project="+sources[1].ID, "application/x-www-form-urlencoded", "task=G-1%2FT-1&text=Beta+answer")
	designStatus(t, out, 200, "")
	for i, s := range []*store.Store{sa, sb} {
		open, err := s.HumanQuestions(t.Context(), graph.TaskRef{GoalID: "G-1", ID: "T-1"})
		if err != nil || len(open) != 2-i || open[0].Seq != questions[i][i] {
			t.Fatal("answer crossed source or skipped smallest target seq", i, open, err)
		}
		other, err := s.HumanQuestions(t.Context(), graph.TaskRef{GoalID: "G-2", ID: "T-2"})
		if err != nil || len(other) != 1 || other[0].Seq != questions[i][2] {
			t.Fatal("answer consumed another Task's smaller seq", other, err)
		}
	}
}

func consoleHumanScope(t *testing.T, s *store.Store, dir string) [3]int64 {
	ref := seedTask(t, s)
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	tasks := []graph.Task{}
	for i, name := range []string{"early", "history", "empty"} {
		tasks = append(tasks, graph.Task{ID: fmt.Sprint(i + 1), Title: name, Spec: "s", Touches: []string{name + ".txt"}, Status: graph.ReadyStatus})
	}
	_, _, err := s.RegisterGoal(t.Context(), graph.Goal{Title: "unrelated", Spec: "s"}, tasks, nil)
	designOK(t, err)
	other := graph.TaskRef{GoalID: "G-2", ID: "T-2"}
	transitionTask(t, s, other, graph.Event{Kind: graph.AttemptStarted})
	early := consoleHumanQuestion(t, s, other)
	first := consoleHumanQuestion(t, s, ref)
	second := consoleHumanQuestion(t, s, ref)
	consoleQuestionLink(t, s, other, early)
	consoleQuestionLink(t, s, ref, first)
	consoleQuestionLink(t, s, ref, second)
	consoleHumanNoise(t, s)
	return [3]int64{first, second, early}
}

func consoleHumanNoise(t *testing.T, s *store.Store) {
	ctx, at := t.Context(), time.Now()
	for range 12 {
		root, err := s.StartRun(ctx, store.Run{GoalID: "G-2", TaskID: "T-3", Attempt: 1, Round: 1, Stage: "implement", StartedAt: at})
		designOK(t, err)
		designOK(t, s.AppendEvent(ctx, root, "note", `{"operator_action":{"action":"reopen"}}`, at))
		child, err := s.StartRun(ctx, store.Run{GoalID: store.LanesGoal, TaskID: store.LanesTask, ParentRun: root, Attempt: 1, Round: 1, Stage: "implement", StartedAt: at})
		designOK(t, err)
		payload, err := json.Marshal(consoleRow{"Instructions": strings.Repeat("unrelated ", 1024), "Items": []any{}})
		designOK(t, err)
		designOK(t, s.AppendEvent(ctx, child, "model_request", string(payload), at))
	}
}

func caseInboxShowsDesignReady(t *testing.T) {
	testHome(t)
	t.Run("all-projects", consoleInboxAllProjects)
	t.Run("project-dismiss", consoleDismissProject)
	t.Run("draft asks", consoleInboxDesignAsks)
	t.Run("stalled", consoleInboxDesignStalled)
	for _, action := range []string{"register", "revision", "dismiss"} {
		t.Run(action, func(t *testing.T) {
			dir, s, _, h := writeConsole(t)
			ctx := context.Background()
			chat := consoleReadyDesign(t, s)
			stored, _, err := s.DesignChat(ctx, chat)
			designOK(t, err)
			key := fmt.Sprintf("design-ready:%d/D-1:r1", chat)
			inbox := consoleInboxOf(t, s, dir)
			if len(inbox) != 1 {
				t.Fatal(inbox)
			}
			want := consoleRow{
				"kind": "design_ready", "id": fmt.Sprintf("%d/D-1", chat), "chat": float64(chat), "draft": "D-1", "revision": float64(1),
				"title": stored.Title, "text": fmt.Sprintf("대화 %s에서 등록 준비가 된 설계가 있습니다.", stored.Title), "key": key,
			}
			for field, value := range want {
				if inbox[0][field] != value {
					t.Fatalf("%s = %v; want %v", field, inbox[0][field], value)
				}
			}
			switch action {
			case "register":
				body := fmt.Sprintf(`{"chat":%d,"draft":"D-1","revision":1}`, chat)
				designStatus(t, consolePost(h, "/design/register", body), 200, `"goal":"G-1"`)
			case "revision":
				// Advance an already reviewed draft without reopening its completed turn.
				var revision int64
				err := compareDB(t, dir).QueryRowContext(ctx, `UPDATE design_drafts SET revision=revision+1,updated_at=? WHERE chat_id=? AND id='D-1' RETURNING revision`, time.Now().UTC().Format(time.RFC3339), chat).Scan(&revision)
				if err != nil || revision != 2 {
					t.Fatal(revision, err)
				}
			case "dismiss":
				body := fmt.Sprintf(`{"keys":[%q]}`, key)
				designStatus(t, consolePost(h, "/inbox/dismiss", body), 200, "")
				ready, err := s.DesignReady(ctx)
				if err != nil || len(ready) != 1 {
					t.Fatal("dismiss changed readiness", ready, err)
				}
			}
			if inbox = consoleInboxOf(t, s, dir); len(inbox) != 0 {
				t.Fatal("design card remains after "+action, inbox)
			}
		})
	}
}

func consoleInboxDesignAsks(t *testing.T) {
	for _, kind := range []string{"draft", "revise"} {
		for _, action := range []string{"answer", "dismiss"} {
			t.Run(kind+"/"+action, func(t *testing.T) {
				dir, s, _, h := writeConsole(t)
				ctx, at := t.Context(), time.Now()
				q, err := s.AcceptDesignTurn(ctx, 0, store.DesignTurnInput{Text: "초안 상담", AcceptsChoices: true}, at)
				designOK(t, err)
				card := json.RawMessage(fmt.Sprintf(`{"kind":%q,"questions":[{"title":"초안","options":[{"id":"go","label":"진행"},{"id":"later","label":"아직"}],"recommended":"go"}]}`, kind))
				designOK(t, s.AnswerDesignTurn(ctx, q.ID, 0, "결과와 확인 방법", store.DesignTurnMeta{Decision: card}, at))
				chat, _, err := s.DesignChat(ctx, q.ChatID)
				designOK(t, err)
				id := fmt.Sprintf("%d/%d", q.ChatID, q.ID)
				key := "design-ask:" + id
				text := "대화 %s에서 초안 작성 여부를 묻고 있습니다."
				if kind == "revise" {
					text = "대화 %s에서 초안 수정 여부를 묻고 있습니다."
				}
				rows := consoleInboxOf(t, s, dir)
				if len(rows) != 1 {
					t.Fatal(rows)
				}
				for field, want := range (consoleRow{
					"kind": "design_ask", "id": id, "chat": float64(q.ChatID), "source_turn_id": float64(q.ID),
					"ask": kind, "title": chat.Title, "text": fmt.Sprintf(text, chat.Title), "key": key,
				}) {
					if rows[0][field] != want {
						t.Fatalf("%s = %v; want %v", field, rows[0][field], want)
					}
				}
				if action == "answer" {
					body := fmt.Sprintf(`{"chat":%d,"source_turn_id":%d,"request_id":"inbox-ask","accepts_choices":true,"answers":[{"option_id":"go"}]}`, q.ChatID, q.ID)
					designStatus(t, consolePost(h, "/design/choice/answer", body), 200, "")
				} else {
					dismissConsoleKeys(t, h, key)
				}
				if rows := consoleInboxOf(t, s, dir); len(rows) != 0 {
					t.Fatal("ask remains after "+action, rows)
				}
				t.Run("stored card state", func(t *testing.T) {
					chat, turns, err := s.DesignChatSnapshot(ctx, q.ChatID)
					designOK(t, err)
					if action == "dismiss" {
						if chat.PendingChoiceID != q.ID || len(turns) != 1 || !turns[0].ChoiceClosedAt.IsZero() {
							t.Fatal("dismiss changed the card", chat, turns)
						}
					} else if len(turns) != 2 || chat.PendingChoiceID != 0 || turns[1].Kind != "answer" || turns[1].SourceTurnID == nil || *turns[1].SourceTurnID != q.ID || !turns[1].AcceptsChoices || string(turns[1].Answers) != `[{"option_id":"go"}]` {
						t.Fatal("go answer was not saved", chat, turns)
					}
				})
			})
		}
	}
}

func consoleStalledDesign(t *testing.T, s *store.Store, chat int64, chains []string, at time.Time) (int64, int64, int64) {
	t.Helper()
	ctx := t.Context()
	var revision int64
	var sourceTurn int64
	if chat == 0 {
		var err error
		chat, sourceTurn, err = s.AddDesignTurn(ctx, 0, store.DesignTurnInput{Text: "stalled design"}, at)
		designOK(t, err)
		_, revision, err = s.SaveDesignTurnDraft(ctx, chat, sourceTurn, "", []byte(issueSpec), at)
		designOK(t, err)
	} else {
		turn, err := s.AcceptDesignTurn(ctx, chat, store.DesignTurnInput{Text: "revise stalled"}, at)
		designOK(t, err)
		sourceTurn = turn.ID
		_, revision, err = s.SaveDesignTurnDraft(ctx, chat, sourceTurn, "D-1", []byte(issueSpec), at)
		designOK(t, err)
	}
	designOK(t, s.AnswerDesignTurnThen(ctx, sourceTurn, 0, "review", store.DesignTurnMeta{}, at, &store.DesignTurnNext{Kind: "review", Text: "review D-1"}))
	pending, err := s.PendingDesignTurns(ctx)
	designOK(t, err)
	reviewTurn := pending[len(pending)-1]
	run, err := s.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design_review", StartedAt: at})
	designOK(t, err)
	_, err = s.ClaimDesignQueue(ctx, chat, reviewTurn.ID, 0, run, at)
	designOK(t, err)
	rawChains, err := json.Marshal(chains)
	designOK(t, err)
	result := fmt.Sprintf(`{"revision":%d,"draft":"D-1","review":{"verdict":"changes_requested","summary":"stalled"},"stalled":true,"stalled_chains":%s}`, revision, rawChains)
	designOK(t, s.FinishRun(ctx, run, "succeeded", "", result, at))
	designOK(t, s.AnswerDesignTurn(ctx, reviewTurn.ID, run, "changes requested", store.DesignTurnMeta{}, at))
	return chat, reviewTurn.ID, revision
}

func consoleInboxDesignStalled(t *testing.T) {
	t.Run("dismiss_and_restall", func(t *testing.T) {
		dir, s, _, h := writeConsole(t)
		ctx := t.Context()
		at := time.Date(2026, 10, 21, 12, 0, 0, 0, time.UTC)
		chat, turn1, rev1 := consoleStalledDesign(t, s, 0, []string{"r1-1 → r2-1 → r3-1"}, at)
		stored, turnsBefore, err := s.DesignChat(ctx, chat)
		designOK(t, err)
		id1 := fmt.Sprintf("%d/%d", chat, turn1)
		key1 := "design-stalled:" + id1
		inbox := consoleInboxOf(t, s, dir)
		if len(inbox) != 1 {
			t.Fatal(inbox)
		}
		want := consoleRow{
			"kind": "design_stalled", "id": id1, "chat": float64(chat), "goal": nil, "revision": float64(rev1),
			"at": at.Format(time.RFC3339), "title": stored.Title,
			"text": fmt.Sprintf("대화 %s의 설계 검토 r%d에서 같은 지적이 두 번 연달아 해결되지 않아(r1-1 → r2-1 → r3-1) 자동 수정을 멈췄습니다.", stored.Title, rev1),
			"key":  key1,
		}
		for field, value := range want {
			if inbox[0][field] != value {
				t.Fatalf("%s = %v; want %v", field, inbox[0][field], value)
			}
		}
		dismissConsoleKeys(t, h, key1)
		if inbox = consoleInboxOf(t, s, dir); len(inbox) != 0 {
			t.Fatal("dismissed stalled row remained", inbox)
		}
		stalled, err := s.DesignStalled(ctx)
		designOK(t, err)
		_, turnsAfter, err := s.DesignChat(ctx, chat)
		designOK(t, err)
		drafts, err := s.DesignDrafts(ctx, chat)
		designOK(t, err)
		if len(stalled) != 1 || len(turnsAfter) != len(turnsBefore) || len(drafts) != 1 || drafts[0].Revision != rev1 {
			t.Fatal("dismiss changed chat or draft state", stalled, len(turnsAfter), drafts)
		}
		// A later review turn that stalls again gets a new key and reappears in inbox.
		_, turn2, rev2 := consoleStalledDesign(t, s, chat, []string{"r2-1 → r3-1 → r4-1", "r2-2 → r3-2 → r4-2"}, at.Add(time.Minute))
		id2 := fmt.Sprintf("%d/%d", chat, turn2)
		key2 := "design-stalled:" + id2
		inbox = consoleInboxOf(t, s, dir)
		if len(inbox) != 1 || inbox[0]["key"] != key2 || inbox[0]["id"] != id2 || inbox[0]["revision"] != float64(rev2) ||
			inbox[0]["text"] != fmt.Sprintf("대화 %s의 설계 검토 r%d에서 같은 지적이 두 번 연달아 해결되지 않아(r2-1 → r3-1 → r4-1, r2-2 → r3-2 → r4-2) 자동 수정을 멈췄습니다.", stored.Title, rev2) {
			t.Fatal("re-stalled review did not reappear with new key", inbox)
		}
	})
	for _, action := range []string{"user_send", "revision"} {
		t.Run(action, func(t *testing.T) {
			dir, s, _, h := writeConsole(t)
			at := time.Date(2026, 10, 21, 13, 0, 0, 0, time.UTC)
			chat, _, _ := consoleStalledDesign(t, s, 0, []string{"r1-1 → r2-1 → r3-1"}, at)
			if inbox := consoleInboxOf(t, s, dir); len(inbox) != 1 {
				t.Fatal(inbox)
			}
			if action == "user_send" {
				designStatus(t, designPost(h, "/design/send", chat, 0, "방향 정함"), 200, "")
			} else {
				compareSQL(t, compareDB(t, dir), `UPDATE design_drafts SET revision=revision+1,updated_at=? WHERE chat_id=? AND id='D-1'`, at.Add(time.Minute).Format(time.RFC3339), chat)
			}
			if inbox := consoleInboxOf(t, s, dir); len(inbox) != 0 {
				t.Fatal("stalled notice remained after "+action, inbox)
			}
		})
	}
	t.Run("goal_room_title", func(t *testing.T) {
		dir, s, _, _ := writeConsole(t)
		seedTask(t, s)
		at := time.Date(2026, 10, 21, 14, 0, 0, 0, time.UTC)
		chat, _, _ := consoleStalledDesign(t, s, 0, []string{"r1-1 → r2-1 → r3-1"}, at)
		compareSQL(t, compareDB(t, dir), `UPDATE design_chats SET goal_id='G-1',title='Old Title' WHERE id=?`, chat)
		inbox := consoleInboxOf(t, s, dir)
		if len(inbox) != 1 || inbox[0]["title"] != "G-1 · goal" || inbox[0]["goal"] != nil || !strings.Contains(fmt.Sprint(inbox[0]["text"]), "G-1 · goal") {
			t.Fatal("goal room title mismatch", inbox)
		}
	})
}

func consoleInboxAllProjects(t *testing.T) {
	testHome(t)
	a, sa := executionTestProject(t)
	b, sb := executionTestProject(t)
	home := filepath.Join(a, "home")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b, Name: "Beta"}})
	chatA, chatB := consoleReadyDesign(t, sa), consoleReadyDesign(t, sb)
	if chatA != chatB {
		t.Fatal("expected colliding chat IDs", chatA, chatB)
	}
	signals := screenSignals(t.Context(), a)
	sources := consoleProjectSources(a).Sources
	events := openScreen(t, signals, a, "?project="+sources[0].ID+","+sources[1].ID)
	base := nextScreen(t, events)
	if base.event != "base" {
		t.Fatal(base)
	}
	rows := base.data["sources"].([]any)
	if len(rows) != 2 {
		t.Fatal(base)
	}
	for i, value := range rows {
		row := value.(map[string]any)
		inbox := row["snapshot"].(map[string]any)["inbox"].([]any)
		if len(inbox) != 1 {
			t.Fatal(row)
		}
		item := inbox[0].(map[string]any)
		if item["kind"] != "design_ready" || item["project"] != sources[i].ID || item["project_name"] != sources[i].Name {
			t.Fatal("inbox source", item)
		}
	}
	h := designFresh(a, sa)
	body := fmt.Sprintf(`{"chat":%d,"draft":"D-1","revision":1}`, chatB)
	out := projectRequest(h, "POST", "/design/register?project="+sources[1].ID, "application/json", body)
	designStatus(t, out, 200, `"goal":"G-1"`)
	goalsA, err := sa.Goals(t.Context())
	designOK(t, err)
	goalsB, err := sb.Goals(t.Context())
	designOK(t, err)
	if len(goalsA) != 0 || len(goalsB) != 1 {
		t.Fatal("register crossed sources", goalsA, goalsB)
	}
	readyA, err := sa.DesignReady(t.Context())
	designOK(t, err)
	readyB, err := sb.DesignReady(t.Context())
	designOK(t, err)
	if len(readyA) != 1 || len(readyB) != 0 {
		t.Fatal("registration changed another inbox", readyA, readyB)
	}
	signals.change(b, []string{"design_drafts"})
	changed := screenFind(t, screenBatch(t, events), "rows").data
	if changed["source"] != sources[1].ID || len(changed["inbox"].([]any)) != 0 {
		t.Fatal("registered card remains in source stream", changed)
	}
}

func consoleFailRun(t *testing.T, s *store.Store, task, stage string, round int, failure graph.Failure) int64 {
	id, err := s.StartRun(context.Background(), store.Run{GoalID: "G-1", TaskID: task, Attempt: 1, Round: round, Stage: stage, StartedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(context.Background(), id, "failed", failure, `{}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	return id
}

func consoleInboxScreenNames(t *testing.T) {
	testHome(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, code := range []string{"ko", "en"} {
		t.Run(code, func(t *testing.T) {
			designOK(t, lang.Save(home, code))
			data := consoleData{Engine: consoleRow{"state": "stopped", "stopped_at": "2026-10-26T00:00:00Z", "stop_reason": "exit", "last_exit": 1, "restarts": 0}}
			consoleSystemInbox(&data)
			text := fmt.Sprint(data.Inbox[len(data.Inbox)-1]["text"])
			if !strings.Contains(text, "이유: exit") && !strings.Contains(text, "Reason: exit") {
				t.Fatal(data.Inbox)
			}
		})
	}
}

func consoleInboxOf(t *testing.T, s *store.Store, dir string) []consoleRow {
	var d consoleData
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/snapshot")), &d); err != nil {
		t.Fatal(err)
	}
	return d.Inbox
}

func consoleBlockedTask(t *testing.T, s *store.Store, dir string, ref graph.TaskRef, reason string, round int) int64 {
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	id := consoleFailRun(t, s, ref.ID, "implement", round, graph.Interrupted)
	compareSQL(t, compareDB(t, dir), `UPDATE tasks SET status='blocked',blocked_reason=? WHERE goal_id=? AND id=?`, reason, ref.GoalID, ref.ID)
	return id
}
