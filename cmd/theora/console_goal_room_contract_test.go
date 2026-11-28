package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestConsoleGoalRoomSend(t *testing.T) {
	testHome(t)
	t.Run("first message and retry", checkConsoleGoalRoomFirst)
	t.Run("strict target and rollback", checkConsoleGoalRoomRejects)
	t.Run("stored model and open card by chat and goal", checkConsoleGoalRoomModel)
	t.Run("scope failure only blocks creation", checkConsoleGoalRoomScope)
	t.Run("Goal number uses the source prefix", checkConsoleGoalRoomPrefix)
	t.Run("reserved goals are not send targets", checkConsoleGoalRoomReserved)
	t.Run("compare and revert goals are send targets", checkConsoleGoalRoomDerived)
	t.Run("concurrent first messages", checkConsoleGoalRoomConcurrent)
}

const (
	goalRoomUnresolvedModel = `{"roles":{"reviewer":{"provider":"codex","model":"unknown-window","effort":"high"}}}`
	// Valid JSON with an assistant scope the console refuses, so a new chat cannot be prepared.
	goalRoomInvalidScope = `{"assistant":{"mode":"invalid","detect_threshold":0.8}}`
)

// Both addresses run one admission rule: a stored model outranks a prepared default,
// a prepared failure only blocks the work it would have to do, and a retry keeps its identity.
func checkConsoleGoalRoomModel(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	ctx := t.Context()
	ref := seedTask(t, s)
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	question := consoleHumanQuestion(t, s, ref)
	transitionTask(t, s, ref, graph.Event{Kind: graph.UserStopped})
	writeTestFile(t, settingsPath(), designRoomConfig)
	// A question posts without an initial model, so this room has no stored selection.
	chat := consoleQuestionLink(t, s, ref, question)
	// The room also holds an open decision card, the write that happens before the model verdict.
	card := designOpenCard(t, s, chat)
	h := designFresh(dir, s)
	before, turns, err := s.DesignChat(ctx, chat)
	designOK(t, err)
	if before.Model != "" || before.PendingChoiceID != card || len(turns) != 2 {
		t.Fatal("fixture requires an empty stored model and an open card", before, turns)
	}
	byGoal := fmt.Sprintf(`{"goal":%q,"text":"A reply","request_id":"goal-reply"}`, ref.GoalID)
	byChat := fmt.Sprintf(`{"chat":%d,"text":"A reply","request_id":"chat-reply"}`, chat)
	// With no stored model both addresses report the same missing default and keep card, turns and room.
	writeTestFile(t, settingsPath(), goalRoomUnresolvedModel)
	goalMissing, chatMissing := consolePost(h, "/design/send", byGoal), consolePost(h, "/design/send", byChat)
	designStatus(t, goalMissing, 400, "")
	designStatus(t, chatMissing, 400, "")
	if goalMissing.Body.String() != chatMissing.Body.String() {
		t.Fatal("different model errors by target", goalMissing.Body, chatMissing.Body)
	}
	checkConsoleGoalRoomUnchanged(t, s, chat, before, turns)
	// A stored selection makes both addresses independent of the prepared default.
	checkConsoleGoalRoomStored(t, h, s, chat, byChat, byGoal)
}

func designOpenCard(t *testing.T, s *store.Store, chat int64) int64 {
	t.Helper()
	ctx, at := t.Context(), time.Now()
	q, err := s.AcceptDesignTurn(ctx, chat, store.DesignTurnInput{Text: "choose", AcceptsChoices: true}, at)
	designOK(t, err)
	card := json.RawMessage(`{"questions":[{"title":"방향","options":[{"id":"a","label":"수정"}]}]}`)
	designOK(t, s.AnswerDesignTurn(ctx, q.ID, 0, "choose", store.DesignTurnMeta{Decision: card}, at))
	return q.ID
}

// A broken scope default only blocks the room it would have to create.
func checkConsoleGoalRoomScope(t *testing.T) {
	home := projectHome(t)
	startup, startupStore := projectStore(t)
	dir, s := projectStore(t)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: dir}})
	source := consoleProjectSources(startup).Sources[1].ID
	sendPath := "/design/send?project=" + source
	ctx := t.Context()
	ref := seedTask(t, s)
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	question := consoleHumanQuestion(t, s, ref)
	transitionTask(t, s, ref, graph.Event{Kind: graph.UserStopped})
	writeTestFile(t, settingsPath(), designRoomConfig)
	chat := consoleQuestionLink(t, s, ref, question)
	h := designFresh(startup, startupStore)
	// Only the target's own config is broken; model preparation reads the valid startup/home config.
	writeTestFile(t, projectConfigPath(dir), `{"project":{"branch":null}}`)
	// A new message addressed to the existing Goal room is admitted: no chat would be created.
	accepted, turn := consoleRoomSendResult(t, consolePost(h, sendPath, fmt.Sprintf(`{"goal":%q,"text":"Existing room","request_id":"existing-reply"}`, ref.GoalID)))
	if accepted != chat {
		t.Fatal("existing room moved", accepted, chat)
	}
	if stored, err := s.DesignTurn(ctx, turn); err != nil || stored.Text != "Existing room" {
		t.Fatal("existing room rejected a new message under a broken scope default", stored, err)
	}
	// A Goal that has no room yet needs the scope, so it is refused and leaves no room or turn.
	freshGoal, _, err := s.RegisterGoal(ctx, graph.Goal{Title: "Fresh Goal", Spec: "s"}, []graph.Task{{Title: "t", Spec: "s", Touches: []string{"t.txt"}, Status: graph.ReadyStatus}}, nil)
	designOK(t, err)
	var rooms, turns int
	designOK(t, compareDB(t, dir).QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM design_chats), (SELECT COUNT(*) FROM design_turns)`).Scan(&rooms, &turns))
	fresh := fmt.Sprintf(`{"goal":%q,"text":"New room","request_id":"fresh-reply"}`, freshGoal.ID)
	designStatus(t, consolePost(h, sendPath, fresh), 500, "config values must not be null")
	var afterRooms, afterTurns int
	designOK(t, compareDB(t, dir).QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM design_chats), (SELECT COUNT(*) FROM design_turns)`).Scan(&afterRooms, &afterTurns))
	if afterRooms != rooms || afterTurns != turns {
		t.Fatalf("refused creation wrote a room or turn: %d/%d -> %d/%d", rooms, turns, afterRooms, afterTurns)
	}
	// Repair only the target scope source: the identical first message now creates its room.
	writeTestFile(t, projectConfigPath(dir), `{}`)
	created, _ := consoleRoomSendResult(t, consolePost(h, sendPath, fresh))
	if created == chat {
		t.Fatal("fresh Goal reused another Goal's room", created)
	}
}

// A Goal room exposes its Goal seq and title, so the source's own prefix can name it.
func checkConsoleGoalRoomPrefix(t *testing.T) {
	home := projectHome(t)
	dir, s := projectStore(t)
	ref := seedTask(t, s)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: dir, Prefix: "OT"}})
	if prefix := consoleProjectSources(dir).Sources[0].Prefix; prefix != "OT" {
		t.Fatalf("fixture requires a registered prefix, got %q", prefix)
	}
	h := designFresh(dir, s)
	chat, _ := consoleRoomSendResult(t, consolePost(h, "/design/send", `{"goal":"G-1","text":"First message","request_id":"prefix-first"}`))
	goal, err := s.Goal(t.Context(), ref.GoalID)
	designOK(t, err)
	for _, row := range []struct {
		name string
		row  map[string]any
	}{{"list", checkConsoleRoomCount(t, h, 1)[0].(map[string]any)}, {"detail", designRead(t, h, fmt.Sprintf("/api/design/%d", chat))["chat"].(map[string]any)}} {
		if row.row["goal"] != ref.GoalID || row.row["goal_seq"] != float64(goal.Seq) || row.row["goal_title"] != goal.Title {
			t.Fatalf("%s row did not expose the Goal identity: %v", row.name, row.row)
		}
	}
}

func checkConsoleGoalRoomUnchanged(t *testing.T, s *store.Store, chat int64, before store.DesignChat, turns []store.DesignTurn) {
	t.Helper()
	after, rejected, err := s.DesignChat(t.Context(), chat)
	designOK(t, err)
	if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(turns, rejected) {
		t.Fatal("rejected model changed room, card or turns", before, after, rejected)
	}
}

// A stored selection keeps both addresses working, and a repeated request_id keeps its turn.
func checkConsoleGoalRoomStored(t *testing.T, h http.Handler, s *store.Store, chat int64, sends ...string) {
	ctx := t.Context()
	writeTestFile(t, settingsPath(), designRoomConfig)
	designStatus(t, consolePost(h, "/design/model", fmt.Sprintf(`{"chat":%d,"model":%s}`, chat, designSecondPick)), 200, "")
	writeTestFile(t, settingsPath(), goalRoomUnresolvedModel)
	first := map[string]int64{}
	for _, body := range sends {
		got, turn := consoleRoomSendResult(t, consolePost(h, "/design/send", body))
		if got != chat {
			t.Fatal("send changed room", got, chat)
		}
		first[body] = turn
	}
	_, turns, err := s.DesignChat(ctx, chat)
	designOK(t, err)
	for body, turn := range first {
		for _, stored := range turns {
			if stored.ID == turn && stored.Model == "" {
				t.Fatal("accepted turn lost the stored selection", body, stored)
			}
		}
	}
	checkTaskQuestionInitialModel(t, turns[len(turns)-1].Model, "second")
	// A retry keeps both its room and its turn after the defaults break again.
	writeTestFile(t, settingsPath(), goalRoomInvalidScope)
	for _, body := range sends {
		got, turn := consoleRoomSendResult(t, consolePost(h, "/design/send", body))
		if got != chat || turn != first[body] {
			t.Fatal("retry changed identity", got, turn, first[body], chat)
		}
	}
}

func checkConsoleGoalRoomFirst(t *testing.T) {
	dir, s := projectStore(t)
	ref := seedTask(t, s)
	h := designFresh(dir, s)
	task := designRead(t, h, "/api/task/G-1/T-1")
	if task["goal"] != ref.GoalID || len(task["human_questions"].([]any)) != 0 {
		t.Fatal(task)
	}
	designRead(t, h, "/api/goal/G-1")
	checkConsoleRoomCount(t, h, 0)

	const first = `{"goal":"G-1","text":"First message","request_id":"first"}`
	chat, turn := consoleRoomSendResult(t, projectRequest(h, "POST", "/design/send", "application/json", first))
	if gotChat, gotTurn := consoleRoomSendResult(t, projectRequest(h, "POST", "/design/send", "application/json", first)); gotChat != chat || gotTurn != turn {
		t.Fatal("retry returned different identities", gotChat, gotTurn, chat, turn)
	}
	designStatus(t, consolePost(h, "/design/send", `{"goal":"G-1","text":"Changed message","request_id":"first"}`), 409, "")
	room := checkConsoleRoomCount(t, h, 1)[0].(map[string]any)
	goal, err := s.Goal(t.Context(), ref.GoalID)
	designOK(t, err)
	if room["id"] != float64(chat) || room["goal"] != ref.GoalID || room["title"] != fmt.Sprintf("G-%d · goal", goal.Seq) {
		t.Fatal(room)
	}
	detail := designRead(t, h, fmt.Sprintf("/api/design/%d", chat))
	turns := detail["turns"].([]any)
	if detail["chat"].(map[string]any)["goal"] != ref.GoalID || len(turns) != 1 {
		t.Fatal(detail)
	}
	input := turns[0].(map[string]any)
	if input["id"] != float64(turn) || input["text"] != "First message" || input["delivery"] != "ready" {
		t.Fatal(input)
	}
}

func checkConsoleGoalRoomRejects(t *testing.T) {
	home := projectHome(t)
	dir, s := projectStore(t)
	seedTask(t, s)
	foreign, _ := projectStore(t)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: foreign}})
	other := consoleProjectSources(dir).Sources[1].ID
	h := designFresh(dir, s)
	for _, row := range []struct {
		query, body string
		status      int
	}{
		{"", `{"chat":1,"goal":"G-1","text":"both"}`, 400},
		{"", `{"chat":0,"goal":"G-1","text":"both"}`, 400},
		{"", `{"goal":null,"text":"invalid goal"}`, 400},
		{"", `{"goal":"G-99","text":"missing"}`, 404},
		{"", `{"goal":"G-1","source":"other","text":"foreign body"}`, 400},
		{"?source=" + other, `{"goal":"G-1","text":"foreign route"}`, 400},
		{"?project=" + other, `{"goal":"G-1","text":"foreign database"}`, 404},
		{"?project=unknown", `{"goal":"G-1","text":"unknown source"}`, 400},
	} {
		designStatus(t, consolePost(h, "/design/send"+row.query, row.body), row.status, "")
	}
	compareSQL(t, compareDB(t, dir), `CREATE TRIGGER reject_goal_room_turn BEFORE INSERT ON design_turns
	 WHEN NEW.text='reject turn' BEGIN SELECT RAISE(ABORT,'test rejects turn after room creation'); END`)
	designStatus(t, consolePost(h, "/design/send", `{"goal":"G-1","text":"reject turn"}`), 500, "test rejects turn after room creation")
	checkConsoleRoomCount(t, h, 0)
}

func checkConsoleGoalRoomReserved(t *testing.T) {
	dir, s := projectStore(t)
	ctx := t.Context()
	run := store.Run{StartedAt: compareAt(0)}
	_, err := s.StartCheckRun(ctx, run)
	designOK(t, err)
	_, err = s.StartWikiRun(ctx, run)
	designOK(t, err)
	h := designFresh(dir, s)
	for _, goal := range []string{store.DesignGoal, store.RetroGoal, store.LanesGoal, store.CheckGoal, store.WikiGoal} {
		t.Run(goal, func(t *testing.T) {
			_, err := s.Goal(t.Context(), goal)
			designOK(t, err)
			body := fmt.Sprintf(`{"goal":%q,"text":"Reserved target","request_id":%q}`, goal, goal)
			designStatus(t, consolePost(h, "/design/send", body), 404, "")
		})
	}
	var chats, turns int
	designOK(t, compareDB(t, dir).QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM design_chats), (SELECT COUNT(*) FROM design_turns)`).Scan(&chats, &turns))
	if chats != 0 || turns != 0 {
		t.Fatalf("reserved sends wrote %d chats and %d turns", chats, turns)
	}
}

func checkConsoleGoalRoomDerived(t *testing.T) {
	dir, s := projectStore(t)
	ref := seedTask(t, s)
	h := designFresh(dir, s)
	for _, tc := range []struct {
		name    string
		compare bool
		task    graph.Task
	}{
		{"compare", true, graph.Task{Title: "arm", Spec: "s", Touches: []string{"a.txt"}, Compare: `{"source":"G-1/T-1","pair":1,"arm":"a"}`, Status: graph.ReadyStatus}},
		{"revert", false, graph.Task{Title: "revert", Spec: "s", Touches: []string{"a.txt"}, Reverts: ref.GoalID + "/" + ref.ID, Status: graph.ReadyStatus}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			created, _, err := s.RegisterGoal(t.Context(), graph.Goal{Title: tc.name, Spec: "s", Compare: tc.compare}, []graph.Task{tc.task}, nil)
			designOK(t, err)
			body := fmt.Sprintf(`{"goal":%q,"text":"First message","request_id":%q}`, created.ID, created.ID)
			chat, turn := consoleRoomSendResult(t, consolePost(h, "/design/send", body))
			detail := designRead(t, h, fmt.Sprintf("/api/design/%d", chat))
			turns := detail["turns"].([]any)
			if detail["chat"].(map[string]any)["goal"] != created.ID || len(turns) != 1 || turns[0].(map[string]any)["id"] != float64(turn) {
				t.Fatal(detail)
			}
		})
	}
	checkConsoleRoomCount(t, h, 2)
}

func checkConsoleGoalRoomConcurrent(t *testing.T) {
	dir, first := projectStore(t)
	seedTask(t, first)
	second, err := store.Open(filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	designOK(t, err)
	t.Cleanup(func() { designOK(t, second.Close()) })
	arrived := make(chan struct{}, 2)
	release := make(chan struct{})
	results := make(chan *httptest.ResponseRecorder, 2)
	for i, s := range []*store.Store{first, second} {
		h := designFresh(dir, s)
		go func(h http.Handler, i int) {
			arrived <- struct{}{}
			<-release
			body := fmt.Sprintf(`{"goal":"G-1","text":"Message %d","request_id":"concurrent-%d"}`, i, i)
			results <- projectRequest(h, "POST", "/design/send", "application/json", body)
		}(h, i)
	}
	<-arrived
	<-arrived
	close(release)
	a, b := <-results, <-results
	chatA, turnA := consoleRoomSendResult(t, a)
	chatB, turnB := consoleRoomSendResult(t, b)
	if chatA != chatB || turnA == turnB {
		t.Fatal(chatA, chatB, turnA, turnB)
	}
	h := designFresh(dir, first)
	checkConsoleRoomCount(t, h, 1)
	detail := designRead(t, h, fmt.Sprintf("/api/design/%d", chatA))
	if len(detail["turns"].([]any)) != 2 {
		t.Fatal(detail)
	}
}

func checkConsoleRoomCount(t *testing.T, h http.Handler, want int) []any {
	t.Helper()
	rows := designRead(t, h, "/api/design")["chats"].([]any)
	if len(rows) != want {
		t.Fatalf("chat list = %v, want %d rows", rows, want)
	}
	return rows
}

func consoleRoomSendResult(t *testing.T, out *httptest.ResponseRecorder) (chat, turn int64) {
	t.Helper()
	designStatus(t, out, 200, "")
	var reply struct{ Chat, Turn int64 }
	designOK(t, json.Unmarshal(out.Body.Bytes(), &reply))
	if reply.Chat <= 0 || reply.Turn <= 0 {
		t.Fatal(out.Body.String())
	}
	return reply.Chat, reply.Turn
}
