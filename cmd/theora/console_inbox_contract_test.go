package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func caseConsoleHumanQuestions(t *testing.T) {
	testHome(t)
	for _, phase := range []string{"running", "answer_wait", "user_stop"} {
		t.Run(phase, func(t *testing.T) {
			dir, s := projectStore(t)
			ref := seedTask(t, s)
			transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
			question := consoleHumanQuestion(t, s, ref)
			if rows := consoleInboxOf(t, s, dir); len(rows) != 0 {
				t.Fatal("inactive question exposed", rows)
			}
			compareSQL(t, compareDB(t, dir), `UPDATE run_control SET task_inputs_active=1 WHERE id=1; UPDATE tasks SET execution_selected=1 WHERE goal_id='g' AND id='t'`)
			consoleQuestionLink(t, s, ref, question)
			if phase != "running" {
				kind := graph.AnswerWaitExpired
				if phase == "user_stop" {
					kind = graph.UserStopped
				}
				transitionTask(t, s, ref, graph.Event{Kind: kind})
			}
			rows := consoleInboxOf(t, s, dir)
			if len(rows) != 1 || rows[0]["kind"] != "human_question" || rows[0]["question_seq"] != float64(question) || rows[0]["chat"] == nil || rows[0]["title"] != "답 필요: T-4" || rows[0]["text"] != nil {
				t.Fatal(rows)
			}
			consoleHumanQuestionAnswer(t, s, dir, ref, rows[0]["key"].(string))
		})
	}
	t.Run("sources", consoleHumanQuestionSources)
	t.Run("question lifetime", consoleQuestionLifetime)
	t.Run("unlinked question", consoleQuestionUnlinked)
	t.Run("existing room missing question", consoleQuestionMissingDisplay)
	runConsoleBrowser(t, consoleReadRoot, "console_human_question_test.mjs")
}

func consoleQuestionMissingDisplay(t *testing.T) {
	dir, s := projectStore(t)
	ref := seedTask(t, s)
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	compareSQL(t, compareDB(t, dir), `UPDATE run_control SET task_inputs_active=1 WHERE id=1`)
	chat := consoleQuestionLink(t, s, ref, consoleHumanQuestion(t, s, ref))
	question := consoleHumanQuestion(t, s, ref)
	key := fmt.Sprintf("human-question:%d", question)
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
	rows = consoleInboxOf(t, s, dir)
	if len(rows) != 1 {
		t.Fatal(rows)
	}
	for field, want := range (consoleRow{
		"key": key, "question_seq": float64(question), "title": "답 필요: T-4", "chat": float64(chat),
		"text": nil, "instruction": nil, "reason": nil, "run": nil,
	}) {
		if rows[0][field] != want {
			t.Fatal("completed question did not replace detail with its link", field, rows)
		}
	}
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
	out := projectRequest(h, "POST", "/task/tell", "application/x-www-form-urlencoded", "task=g%2Ft&text=use+this")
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
	body := `{"advisor_question":"Which choice?"}`
	designOK(t, s.AppendEvent(ctx, parent, "note", body, at))
	events, err := s.Events(ctx, parent)
	designOK(t, err)
	source := events[len(events)-1].Seq
	child, err := s.StartAdvisor(ctx, parent, source, "question", body, at)
	designOK(t, err)
	result := fmt.Sprintf(`{"request_id":%d,"verdict":"human","summary":"choose path","instruction":"select this","reason":"human only"}`, source)
	designOK(t, s.FinishAdvisor(ctx, child.ID, "succeeded", "", result, store.Usage{}, at))
	events, err = s.Events(ctx, child.ID)
	designOK(t, err)
	return events[len(events)-1].Seq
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
	out := projectRequest(h, "POST", "/task/tell?project="+sources[1].ID, "application/x-www-form-urlencoded", "task=g%2Ft&text=Beta+answer")
	designStatus(t, out, 200, "")
	for i, s := range []*store.Store{sa, sb} {
		open, err := s.HumanQuestions(t.Context(), graph.TaskRef{GoalID: "g", ID: "t"})
		if err != nil || len(open) != 2-i || open[0].Seq != questions[i][i] {
			t.Fatal("answer crossed source or skipped smallest target seq", i, open, err)
		}
		other, err := s.HumanQuestions(t.Context(), graph.TaskRef{GoalID: "noise", ID: "early"})
		if err != nil || len(other) != 1 || other[0].Seq != questions[i][2] {
			t.Fatal("answer consumed another Task's smaller seq", other, err)
		}
	}
}

func consoleHumanScope(t *testing.T, s *store.Store, dir string) [3]int64 {
	ref := seedTask(t, s)
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	tasks := []graph.Task{}
	for _, id := range []string{"early", "history", "empty"} {
		tasks = append(tasks, graph.Task{GoalID: "noise", ID: id, Status: graph.ReadyStatus})
	}
	designOK(t, s.AddGoal(t.Context(), graph.Goal{ID: "noise", Title: "unrelated"}, tasks, nil))
	other := graph.TaskRef{GoalID: "noise", ID: "early"}
	transitionTask(t, s, other, graph.Event{Kind: graph.AttemptStarted})
	early := consoleHumanQuestion(t, s, other)
	first := consoleHumanQuestion(t, s, ref)
	second := consoleHumanQuestion(t, s, ref)
	compareSQL(t, compareDB(t, dir), `UPDATE run_control SET task_inputs_active=1 WHERE id=1`)
	consoleQuestionLink(t, s, other, early)
	consoleQuestionLink(t, s, ref, first)
	consoleQuestionLink(t, s, ref, second)
	consoleHumanNoise(t, s)
	return [3]int64{first, second, early}
}

func consoleHumanNoise(t *testing.T, s *store.Store) {
	ctx, at := t.Context(), time.Now()
	for range 12 {
		root, err := s.StartRun(ctx, store.Run{GoalID: "noise", TaskID: "history", Attempt: 1, Round: 1, Stage: "implement", StartedAt: at})
		designOK(t, err)
		designOK(t, s.AppendEvent(ctx, root, "note", `{"operator_action":{"action":"retry"}}`, at))
		child, err := s.StartRun(ctx, store.Run{GoalID: store.LanesGoal, TaskID: store.LanesTask, ParentRun: root, Attempt: 1, Round: 1, Stage: "implement", StartedAt: at})
		designOK(t, err)
		payload, err := json.Marshal(consoleRow{"Instructions": strings.Repeat("unrelated ", 1024), "Items": []any{}})
		designOK(t, err)
		designOK(t, s.AppendEvent(ctx, child, "model_request", string(payload), at))
	}
}

func caseInboxHistoricalHandover(t *testing.T) {
	testHome(t)
	for _, result := range []string{"answer", "notice", "error"} {
		t.Run(result, func(t *testing.T) {
			testHome(t)
			dir, s := projectStore(t)
			ctx, at := t.Context(), time.Now()
			ref, _ := telegramAsked(t, s)
			run := telegramEscalate(t, s)
			key := fmt.Sprintf("handover:%s/%s:%d", ref.GoalID, ref.ID, run)
			chat, turn, err := s.AddDesignTurn(ctx, 0, store.DesignTurnInput{Text: "T-5 넘김 분석\n사람 선택"}, at)
			designOK(t, err)
			// Existing analyses have a reserved request id that ordinary input cannot create.
			compareSQL(t, compareDB(t, dir), `UPDATE design_turns SET request_id=? WHERE id=?`, key, turn)
			read := func() []consoleRow {
				var found []consoleRow
				for _, row := range consoleInboxOf(t, s, dir) {
					if row["kind"] == "handover" {
						found = append(found, row)
					}
				}
				return found
			}
			if rows := read(); len(rows) != 0 {
				t.Fatal("unfinished analysis in inbox", rows)
			}
			text := "원인\n답안"
			switch result {
			case "answer":
				designOK(t, s.AnswerDesignTurn(ctx, turn, 0, text+"\n셋째 줄", store.DesignTurnMeta{}, at))
			case "notice":
				text = "분석 안내"
				designOK(t, s.AnswerDesignTurn(ctx, turn, 0, "", store.DesignTurnMeta{Notice: text}, at))
			case "error":
				text = "분석 오류"
				designOK(t, s.FailDesignTurn(ctx, turn, 0, text, store.DesignTurnMeta{}))
			}
			rows := read()
			if len(rows) != 1 {
				t.Fatal(rows)
			}
			for field, want := range (consoleRow{"chat": float64(chat), "key": key, "goal": "g", "task": "t", "title": "T-4 | task", "text": text, "assistant_name": "Theora"}) {
				if rows[0][field] != want {
					t.Fatal(field, rows[0][field], want)
				}
			}
			designOK(t, config.SaveAssistantSettings(settingsPath(), "코리스", "sandbox", nil, 0.8, nil))
			if rows = read(); len(rows) != 1 || rows[0]["assistant_name"] != "코리스" {
				t.Fatal("inbox display name did not follow settings", rows)
			}
			if result == "answer" {
				designOK(t, s.DeleteDesignChat(ctx, chat))
			} else {
				designOK(t, s.Answer(ctx, ref, "진행", "human"))
			}
			if rows = read(); len(rows) != 0 {
				t.Fatal("deleted or resolved analysis remains in inbox", rows)
			}
		})
	}
}

func caseInboxLandingCheck(t *testing.T) {
	testHome(t)
	for _, tc := range []struct {
		name, result, text      string
		fix, repeated, thenPass bool
		failures                int
	}{
		{name: "pass", result: `{"items":[{"item":"screen","result":"pass"}]}`},
		{name: "manual", result: `{"items":[{"item":"화면\n모바일\n확인","result":"manual"},{"item":"two","result":"manual"},{"item":"three","result":"manual"},{"item":"four","result":"manual"}]}`, text: "직접 볼 것: 화면\n모바일\n확인, two, three(외 1개)"},
		{name: "registered", result: `{"items":[{"item":"screen","result":"fail"},{"item":"phone","result":"manual"}]}`, text: "실패 1개 · 수정 Goal %d를 등록했습니다 · 직접 볼 것: phone", fix: true},
		{name: "registration failed", result: `{"items":[{"item":"screen","result":"fail"}]}`, text: "실패 1개 · 수정 Goal을 등록하지 못했습니다"},
		{name: "failed again", result: `{"items":[{"item":"screen","result":"fail"}]}`, text: "다시 실패 1개 · 직접 확인이 필요합니다", repeated: true},
		{name: "retry pending", result: `{"error":"first"}`, failures: 1},
		{name: "retry succeeds", result: `{"items":[{"item":"screen","result":"pass"}]}`, failures: 1, thenPass: true},
		{name: "abandoned", result: `{"error":"cannot run\nsecond line"}`, text: "착륙 확인을 실행하지 못했습니다: cannot run", failures: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, s, _, h := writeConsole(t)
			ref := seedTask(t, s)
			transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
			transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "abc"})
			requestRun, err := s.StartRun(t.Context(), store.Run{GoalID: "g", TaskID: "t", Attempt: 1, Stage: "merge", StartedAt: time.Now()})
			designOK(t, err)
			designOK(t, s.RequestCheck(t.Context(), requestRun, "g", time.Now()))
			designOK(t, s.FinishRun(t.Context(), requestRun, "succeeded", "", `{}`, store.Usage{}, time.Now()))
			events, err := s.Events(t.Context(), requestRun)
			designOK(t, err)
			request := events[0].Seq
			if tc.repeated {
				prior, err := s.StartCheckRun(t.Context(), store.Run{Stage: "check", StartedAt: time.Now()})
				designOK(t, err)
				designOK(t, s.AppendEvent(t.Context(), prior, "note", `{"fix_goal":"g"}`, time.Now()))
				designOK(t, s.FinishRun(t.Context(), prior, "succeeded", "", `{}`, store.Usage{}, time.Now()))
			}
			var last int64
			for i := 0; i < max(1, tc.failures); i++ {
				last = consoleLandingRun(t, s, request, tc.result, tc.failures > 0)
			}
			if tc.thenPass {
				last = consoleLandingRun(t, s, request, tc.result, false)
			}
			if tc.fix {
				goal, tasks, edges, err := graph.ParseGoalSpec([]byte(`{"id":"fix-goal","title":"repair","spec":"spec","tasks":[{"id":"fix","title":"repair","spec":"spec","touches":["t.txt"]}]}`))
				designOK(t, err)
				designOK(t, s.AddGoal(t.Context(), goal, tasks, edges))
				designOK(t, s.AppendEvent(t.Context(), last, "note", `{"fix_goal":"fix-goal"}`, time.Now()))
			}
			rows := consoleInboxOf(t, s, dir)
			if tc.text == "" {
				if len(rows) != 0 {
					t.Fatal(rows)
				}
				return
			}
			key := fmt.Sprintf("landing-check:g:%d", last)
			text := tc.text
			if tc.fix {
				fix, err := s.Goal(t.Context(), "fix-goal")
				designOK(t, err)
				text = fmt.Sprintf(text, fix.Seq)
			}
			want := text + fmt.Sprintf(" · .theora/evidence/g/check-%d/", last)
			consoleLandingExpect(t, rows, key, want, tc.fix)
			dismissConsoleKeys(t, h, key)
			if rows := consoleInboxOf(t, s, dir); len(rows) != 0 {
				t.Fatal("dismissed check remains", rows)
			}
			run, err := s.LastRun(t.Context(), graph.TaskRef{GoalID: store.CheckGoal, ID: store.CheckTask}, "check")
			designOK(t, err)
			if run.Result != tc.result {
				t.Fatal("dismiss changed check", run)
			}
		})
	}
}

func consoleLandingExpect(t *testing.T, rows []consoleRow, key, text string, fix bool) {
	if len(rows) != 1 {
		t.Fatal(rows)
	}
	want := consoleRow{"kind": "landing_check", "title": "goal", "text": text, "key": key}
	if fix {
		want["goal"], want["task"] = "fix-goal", "fix"
	}
	for _, field := range []string{"kind", "title", "text", "key", "goal", "task"} {
		if rows[0][field] != want[field] {
			t.Fatal(field, rows, want)
		}
	}
}

func consoleLandingRun(t *testing.T, s *store.Store, request int64, result string, failed bool) int64 {
	id, err := s.StartCheckRun(t.Context(), store.Run{Stage: "check", StartedAt: time.Now()})
	designOK(t, err)
	designOK(t, s.AppendEvent(t.Context(), id, "note", fmt.Sprintf(`{"landing_check":"g","request":%d}`, request), time.Now()))
	status, failure := "succeeded", graph.Failure("")
	if failed {
		status, failure = "failed", graph.InternalError
	}
	designOK(t, s.FinishRun(t.Context(), id, status, failure, result, store.Usage{}, time.Now()))
	return id
}

func caseConsoleRetroStart(t *testing.T) {
	testHome(t)
	runConsoleBrowser(t, consoleReadRoot, "console_retro_start_test.mjs")
}

func caseConsoleInboxDropsResolvedMaestro(t *testing.T) {
	testHome(t)
	t.Run("escalate", consoleInboxEscalateResolves)
	t.Run("screen names", consoleInboxScreenNames)
	t.Run("answer", consoleInboxAnswerNoRow)
	t.Run("done", consoleInboxDoneDropsBoth)
	t.Run("human then designer", consoleInboxDesignerAfterHuman)
}

func caseInboxHistoricalCommand(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	ref, _ := telegramAsked(t, s)
	blocking, payload := newRunRequest(t, s, ref, []string{"go", "version"}, "check host")
	for _, row := range consoleInboxOf(t, s, dir) {
		if row["kind"] == "run_request" {
			t.Fatal("historical command shown for approval", row)
		}
	}
	events, err := s.Events(t.Context(), blocking)
	if err != nil || len(events) != 1 || events[0].Payload != payload {
		t.Fatal("historical request changed", events, err)
	}
}

func caseInboxShowsDesignReady(t *testing.T) {
	testHome(t)
	t.Run("all-projects", consoleInboxAllProjects)
	t.Run("project-dismiss", consoleDismissProject)
	for _, action := range []string{"register", "revision", "dismiss"} {
		t.Run(action, func(t *testing.T) {
			dir, s, _, h := writeConsole(t)
			ctx := context.Background()
			chat := consoleReadyDesign(t, s)
			stored, _, err := s.DesignChat(ctx, chat)
			designOK(t, err)
			key := fmt.Sprintf("design-ready:%d/g:r1", chat)
			inbox := consoleInboxOf(t, s, dir)
			if len(inbox) != 1 {
				t.Fatal(inbox)
			}
			want := consoleRow{
				"kind": "design_ready", "id": fmt.Sprintf("%d/g", chat), "chat": float64(chat), "goal": "g", "revision": float64(1),
				"title": stored.Title, "text": fmt.Sprintf("대화 %s에서 등록 준비가 된 설계가 있습니다.", stored.Title), "key": key,
			}
			for field, value := range want {
				if inbox[0][field] != value {
					t.Fatalf("%s = %v; want %v", field, inbox[0][field], value)
				}
			}
			switch action {
			case "register":
				body := fmt.Sprintf(`{"chat":%d,"goal":"g","revision":1}`, chat)
				designStatus(t, consolePost(h, "/design/register", body), 200, `"goal":"g"`)
			case "revision":
				revision, err := s.PutDesignDraft(ctx, chat, "g", []byte(issueSpec), time.Now())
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
	body := fmt.Sprintf(`{"chat":%d,"goal":"g","revision":1}`, chatB)
	out := projectRequest(h, "POST", "/design/register?project="+sources[1].ID, "application/json", body)
	designStatus(t, out, 200, `"goal":"g"`)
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
	if changed["project"] != sources[1].ID || len(changed["inbox"].([]any)) != 0 {
		t.Fatal("registered card remains in source stream", changed)
	}
}

func consoleFailRun(t *testing.T, s *store.Store, task, stage string, round int, failure graph.Failure) int64 {
	id, err := s.StartRun(context.Background(), store.Run{GoalID: "g", TaskID: task, Attempt: 1, Round: round, Stage: stage, StartedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(context.Background(), id, "failed", failure, `{}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	return id
}

func consoleInboxAnswerNoRow(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	ref := seedTask(t, s)
	consoleNeedsInput(t, s, ref, "Which?", 1)
	if err := s.Answer(context.Background(), ref, "설계대로 진행\n상세", "maestro"); err != nil {
		t.Fatal(err)
	}
	finishConsoleMaestro(t, s, "t", `{"action":"answer","text":"설계대로 진행\n상세"}`)
	if open := consoleInboxOf(t, s, dir); len(open) != 0 {
		t.Fatalf("answer inbox: %+v", open)
	}
}

func consoleInboxDoneDropsBoth(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(`{"id":"g","title":"goal","spec":"spec","tasks":[{"id":"esc","title":"esc","spec":"spec","touches":["esc.txt"]},{"id":"ans","title":"ans","spec":"spec","touches":["ans.txt"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(context.Background(), goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"esc", "ans"} {
		ref := graph.TaskRef{GoalID: "g", ID: id}
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "abc"})
	}
	finishConsoleMaestro(t, s, "esc", `{"action":"escalate","reason":"stale"}`)
	finishConsoleMaestro(t, s, "ans", `{"action":"answer","text":"stale"}`)
	notices, err := s.MaestroNotices(context.Background(), "g")
	if err != nil || len(notices) != 2 {
		t.Fatal(notices, err)
	}
	if n := len(consoleInboxOf(t, s, dir)); n != 0 {
		t.Fatalf("done inbox length %d", n)
	}
}

func consoleInboxEscalateResolves(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	ref := seedTask(t, s)
	consoleNeedsInput(t, s, ref, "Which branch?", 1)
	finishConsoleMaestro(t, s, "t", `{"action":"escalate","to":"human","reason":"Human choice"}`)
	chats, err := s.DesignChats(t.Context())
	if err != nil || len(chats) != 0 {
		t.Fatalf("expected handover without a chat: %+v, %v", chats, err)
	}
	handed := consoleInboxOf(t, s, dir)
	if len(handed) != 2 || handed[0]["kind"] != "needs_input" || handed[0]["text"] != "Which branch?" || handed[1]["kind"] != "maestro" || handed[1]["text"] != "Human choice" || handed[1]["goal"] != ref.GoalID || handed[1]["task"] != ref.ID {
		t.Fatalf("handed inbox: %+v", handed)
	}
	if err := s.Answer(context.Background(), ref, "use text", "human"); err != nil {
		t.Fatal(err)
	}
	if n := len(consoleInboxOf(t, s, dir)); n != 0 {
		t.Fatalf("ready inbox length %d", n)
	}
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	consoleFailRun(t, s, "t", "implement", 2, graph.NeedsInput)
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.NeedsInput, Question: "Again?", MaxAttempts: 1})
	finishConsoleMaestro(t, s, "t", `{"action":"escalate","to":"human","reason":"Human choice"}`)
	finishConsoleMaestro(t, s, "t", `{"action":"reply","text":"Waiting for human"}`)
	again := consoleInboxOf(t, s, dir)
	if len(again) != 1 || again[0]["kind"] != "needs_input" {
		t.Fatalf("reblock inbox: %+v", again)
	}
}

func consoleInboxDesignerAfterHuman(t *testing.T) {
	testHome(t)
	for _, limit := range []bool{false, true} {
		t.Run(fmt.Sprintf("limit=%t", limit), func(t *testing.T) {
			dir, s := projectStore(t)
			ref := seedTask(t, s)
			blocking := consoleNeedsInput(t, s, ref, "Which?", 1)
			telegramEscalate(t, s)
			noticeDesignerEscalate(t, s)
			if limit {
				if err := s.AppendEvent(t.Context(), blocking, "note", `{"maestro":"limit reached"}`, time.Now()); err != nil {
					t.Fatal(err)
				}
			}
			inbox := consoleInboxOf(t, s, dir)
			want := 1
			if limit {
				want++
			}
			if len(inbox) != want || inbox[0]["kind"] != "needs_input" || inbox[0]["text"] != "Which?" {
				t.Fatal(inbox)
			}
			if limit && (inbox[1]["kind"] != "maestro" || inbox[1]["text"] != lang.Text(lang.Current(), "한도 도달")) {
				t.Fatal(inbox)
			}
		})
	}
}

func consoleInboxScreenNames(t *testing.T) {
	testHome(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir, s := projectStore(t)
	ref := seedTask(t, s)
	id := consoleNeedsInput(t, s, ref, "Which?", 1)
	designOK(t, s.AppendEvent(t.Context(), id, "note", `{"maestro":"limit reached"}`, time.Now()))
	for _, tc := range []struct{ code, title, limit string }{
		{"ko", "조율자", "한도 도달"},
		{"en", "Maestro", "Limit reached"},
	} {
		t.Run(tc.code, func(t *testing.T) {
			designOK(t, lang.Save(home, tc.code))
			inbox := consoleInboxOf(t, s, dir)
			if len(inbox) != 2 || inbox[1]["title"] != tc.title || inbox[1]["text"] != tc.limit {
				t.Fatal(inbox)
			}
			joined := fmt.Sprint(inbox[1]["title"], inbox[1]["text"])
			if strings.Contains(joined, "limit reached") || tc.code == "ko" && strings.Contains(joined, "Maestro") {
				t.Fatal(inbox[1])
			}
			for _, reason := range []string{"maestro", "exit"} {
				data := consoleData{Engine: consoleRow{"state": "stopped", "stopped_at": "2026-10-26T00:00:00Z", "stop_reason": reason, "last_exit": 1, "restarts": 0}}
				consoleSystemInbox(&data)
				want := reason
				if reason == "maestro" {
					want = tc.title
				}
				if !strings.Contains(fmt.Sprint(data.Inbox[len(data.Inbox)-1]["text"]), "이유: "+want) && !strings.Contains(fmt.Sprint(data.Inbox[len(data.Inbox)-1]["text"]), "Reason: "+want) {
					t.Fatal(reason, data.Inbox)
				}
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

func consoleNeedsInput(t *testing.T, s *store.Store, ref graph.TaskRef, question string, round int) int64 {
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	id := consoleFailRun(t, s, ref.ID, "implement", round, graph.NeedsInput)
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.NeedsInput, Question: question, MaxAttempts: 1})
	return id
}

func finishConsoleMaestro(t *testing.T, s *store.Store, task, result string) {
	id, err := s.StartRun(context.Background(), store.Run{GoalID: "g", TaskID: task, Attempt: 1, Round: 1, Stage: "maestro", StartedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(context.Background(), id, "succeeded", "", result, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func noticeDesignerEscalate(t *testing.T, s *store.Store) int64 {
	id := seedRun(t, s, "maestro", 1)
	if err := s.FinishRun(context.Background(), id, "succeeded", "", `{"action":"escalate","to":"designer","reason":"Design choice"}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	return id
}

func startNoticeConsult(t *testing.T, s *store.Store, origin int64) int64 {
	id := seedRun(t, s, "maestro", 1)
	if err := s.AppendEvent(context.Background(), id, "note", fmt.Sprintf(`{"maestro_trigger":{"kind":"consult","consult_of":%d}}`, origin), time.Now()); err != nil {
		t.Fatal(err)
	}
	return id
}
