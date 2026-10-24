package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func caseConsoleRetroStart(t *testing.T) {
	testHome(t)
	runConsoleBrowser(t, consoleModuleDir(t, "console_retro_start_test.mjs", "console_dom_fixture.mjs"), "console_retro_start_test.mjs")
}

func caseConsoleInboxDropsResolvedMaestro(t *testing.T) {
	testHome(t)
	t.Run("escalate", consoleInboxEscalateResolves)
	t.Run("limit", consoleInboxLimitReached)
	t.Run("answer", consoleInboxAnswerNoRow)
	t.Run("done", consoleInboxDoneDropsBoth)
	t.Run("human then designer", consoleInboxDesignerAfterHuman)
}

func caseInboxShowsRunRequest(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	ref, _ := telegramAsked(t, s)
	request := newRunRequest(t, s, ref, []string{"curl", "a  b", "a\nb", "<asset>"}, "download asset\n"+strings.Repeat("a long reason that wraps across lines  ", 30)+"\nthird line\nfourth line: check before approval")
	inbox := consoleInboxOf(t, s, dir)
	found := 0
	for _, row := range inbox {
		if row["kind"] != "run_request" {
			continue
		}
		found++
		argv, _ := json.Marshal(request.Argv)
		if row["argv"] != string(argv) || row["text"] != request.Reason || row["seq"] != float64(request.Seq) || row["title"] != "🔧 명령 승인 T-5 | task" {
			t.Fatal(row)
		}
	}
	if found != 1 {
		t.Fatal(inbox)
	}

	if err := s.ApproveRun(context.Background(), ref, request.Seq, true, "human"); err != nil {
		t.Fatal(err)
	}
	for _, row := range consoleInboxOf(t, s, dir) {
		if row["kind"] == "run_request" {
			t.Fatal("decided request remains", row)
		}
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
	signals := screenSignals(a)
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
	finishConsoleMaestro(t, s, "t", `{"action":"escalate","reason":"Human choice"}`)
	handed := consoleInboxOf(t, s, dir)
	if len(handed) != 2 || handed[0]["kind"] != "needs_input" || handed[1]["kind"] != "maestro" {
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
			if limit && (inbox[1]["kind"] != "maestro" || inbox[1]["text"] != "limit reached") {
				t.Fatal(inbox)
			}
		})
	}
}

func consoleInboxLimitReached(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	ref := seedTask(t, s)
	id := consoleNeedsInput(t, s, ref, "Which?", 1)
	if err := s.AppendEvent(context.Background(), id, "note", `{"maestro":"limit reached"}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	inbox := consoleInboxOf(t, s, dir)
	if len(inbox) != 2 || inbox[1]["text"] != "limit reached" {
		t.Fatalf("limit inbox: %+v", inbox)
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
