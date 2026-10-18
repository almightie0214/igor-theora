package main

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"strings"
	"testing"
	"time"
)

func caseLogAssemblesRequestRefs(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	seedTask(t, s)
	id := seedRun(t, s, "implement", 1)
	ctx := context.Background()
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	payloads := []string{
		`{"Model":"model","Effort":"high","Instructions":"contract","Tools":[],"Keep":0,"Append":[{"item":{"type":"message","role":"user","content":[{"type":"input_text","text":"packet"}]}}]}`,
		`{"Items":[{"type":"function_call","call_id":"a","name":"read_file","arguments":"{}"}]}`,
		`{"type":"function_call_output","call_id":"a","output":"full output"}`,
		`{"Model":"model","Effort":"high","Keep":1,"Append":[{"response":0,"index":0},{"tool_result":"a"}]}`,
	}
	kinds := []string{"model_request", "model_response", "tool_result", "model_request"}
	for i, payload := range payloads {
		if err := s.AppendEvent(ctx, id, kinds[i], payload, at); err != nil {
			t.Fatal(err)
		}
	}
	code, text, stderr := invoke(t, dir, "log", "g/t")
	if code != 0 || stderr != "" || strings.Contains(text, `"Append"`) || strings.Contains(text, `"Keep"`) {
		t.Fatalf("assembled log: %d %q %s", code, text, stderr)
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	marker := "2026-01-02T03:04:05Z model_request instructions: same as first request (8 chars) "
	want := []codex.Item{
		{Kind: "function_call", CallID: "a", Name: "read_file", Arguments: `{}`},
		{Kind: "function_call_output", CallID: "a", Output: "full output"},
	}
	if len(lines) != 5 || !strings.Contains(lines[1], `"Instructions":"contract"`) || !strings.Contains(lines[1], `"text":"packet"`) {
		t.Fatalf("first request: %q", text)
	}
	assertRequestDeltas(t, lines[4:], marker, [][]codex.Item{want})
	assertRawRequests(t, dir, s, id, payloads)
}

func caseLogInterleavesMergeAndGateEvents(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	seedTask(t, s)
	mergeID := seedRun(t, s, "merge", 0)
	gateID := seedRun(t, s, "gate", 1)
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, event := range []store.Event{
		{RunID: gateID, At: at.Add(time.Second), Kind: "tool_result", Payload: `{"gate":"passed"}`},
		{RunID: mergeID, At: at, Kind: "note", Payload: `{ "phase": "start" }`},
		{RunID: mergeID, At: at.Add(time.Second), Kind: "note", Payload: `{"phase":"complete"}`},
	} {
		if err := s.AppendEvent(context.Background(), event.RunID, event.Kind, event.Payload, event.At); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"chronological", nil, "run 1 g/t/a1/merge [running]\n2026-01-02T03:04:05Z note { \"phase\": \"start\" }\nrun 2 g/t/a1/gate-r1 [running]\n2026-01-02T03:04:06Z tool_result {\"gate\":\"passed\"}\nrun 1 g/t/a1/merge [running]\n2026-01-02T03:04:06Z note {\"phase\":\"complete\"}\n"},
		{"raw", []string{"--raw"}, "run 1 g/t/a1/merge [running]\n{ \"phase\": \"start\" }\nrun 2 g/t/a1/gate-r1 [running]\n{\"gate\":\"passed\"}\nrun 1 g/t/a1/merge [running]\n{\"phase\":\"complete\"}\n"},
		{"selected", []string{"--run", "1", "--attempt", "1"}, "run 1 g/t/a1/merge [running]\n2026-01-02T03:04:05Z note { \"phase\": \"start\" }\n2026-01-02T03:04:06Z note {\"phase\":\"complete\"}\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out, stderr := invoke(t, dir, append([]string{"log", "g/t"}, tc.args...)...)
			if code != 0 || out != tc.want || stderr != "" {
				t.Fatalf("log: %d %q %s; want %q", code, out, stderr, tc.want)
			}
		})
	}
}

func caseLogRejectsInvalidRequestRefs(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	seedTask(t, s)
	id := seedRun(t, s, "implement", 1)
	if err := s.AppendEvent(context.Background(), id, "model_request", `{"Keep":20,"Append":[]}`, time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	code, _, stderr := invoke(t, dir, "log", "g/t")
	if code == 0 || !strings.Contains(stderr, "Keep 20") {
		t.Fatalf("invalid references accepted: %d %s", code, stderr)
	}
	code, text, stderr := invoke(t, dir, "log", "g/t", "--raw")
	if code != 0 || stderr != "" || !strings.Contains(text, `{"Keep":20,"Append":[]}`) {
		t.Fatalf("raw should not assemble: %d %q %s", code, text, stderr)
	}
}

func caseStatusHidesFinishedGoals(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	ctx := context.Background()
	for _, id := range []string{"finished", "closed", "active"} {
		addSeqGoal(t, s, `{"id":"`+id+`","title":"Goal","spec":"spec","tasks":[{"id":"t","title":"Task","spec":"spec","touches":["t.txt"]}]}`)
	}
	finishWaitsTask(t, s, graph.TaskRef{GoalID: "finished", ID: "t"})
	if _, err := s.CloseGoal(ctx, "closed", "stop", "human"); err != nil {
		t.Fatal(err)
	}
	for _, all := range []bool{false, true} {
		checkStatusGoalView(t, s, dir, all)
	}
	checkStatusFinishedSelection(t, s, dir)
	checkStatusAllDone(t, s)
}

func caseStatusShowsConsult(t *testing.T) {
	t.Parallel()
	t.Run("destinations", statusConsultDestinations)
	t.Run("consult limit", statusConsultLimit)
	_, s := projectStore(t)
	ref := seedTask(t, s)
	consoleNeedsInput(t, s, ref, "Which?", 1)
	origin := noticeDesignerEscalate(t, s)
	id := startNoticeConsult(t, s, origin)
	finishNoticeConsult(t, s, id)
	for _, phase := range []string{"reply", "next running", "escalate"} {
		if phase == "next running" {
			seedRun(t, s, "maestro", 1)
		}
		if phase == "escalate" {
			id := startNoticeConsult(t, s, origin)
			if err := s.FinishRun(context.Background(), id, "succeeded", "", `{"action":"escalate","to":"human","reason":"환경 선택\n상세"}`, store.Usage{}, time.Now()); err != nil {
				t.Fatal(err)
			}
		}
		var out bytes.Buffer
		if err := statusOutput(context.Background(), s, nil, &out); err != nil {
			t.Fatal(err)
		}
		text := out.String()
		if !strings.Contains(text, "MAESTRO\n") || strings.Count(text, "g/t  consult: 설계대로 경로 추가\n") != 1 || strings.Contains(text, "근거 §2") {
			t.Fatal(phase, text)
		}
		if phase == "escalate" && (!strings.Contains(text, "g/t  consult: 환경 선택\n") || strings.Contains(text, "g/t  escalate:")) {
			t.Fatal(text)
		}
	}
}

func caseUsageOutput(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	ctx := context.Background()
	for _, spec := range []string{
		`{"id":"g","title":"goal","spec":"spec","tasks":[{"id":"t","title":"task","spec":"spec","touches":["t.txt"]},{"id":"z","title":"task","spec":"spec","touches":["z.txt"]}]}`,
		`{"id":"h","title":"goal","spec":"spec","tasks":[{"id":"u","title":"task","spec":"spec","touches":["u.txt"]}]}`,
	} {
		goal, tasks, edges, err := graph.ParseGoalSpec([]byte(spec))
		if err != nil {
			t.Fatal(err)
		}
		if err := s.AddGoal(ctx, goal, tasks, edges); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, run := range []struct {
		goal, task, status string
		usage              store.Usage
	}{
		{"g", "t", "succeeded", store.Usage{Input: 10, CachedInput: 6, Output: 3}},
		{"g", "z", "failed", store.Usage{Input: 20, CachedInput: 8, Output: 4}},
		{"g", "z", "running", store.Usage{}},
		{"h", "u", "succeeded", store.Usage{Input: 5, CachedInput: 2, Output: 1}},
	} {
		id, err := s.StartRun(ctx, store.Run{GoalID: run.goal, TaskID: run.task, Attempt: 1, Round: 1, Stage: "implement", StartedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		if run.status != "running" {
			var failure graph.Failure
			if run.status == "failed" {
				failure = graph.BudgetExhausted
			}
			if err := s.FinishRun(ctx, id, run.status, failure, `{}`, run.usage, at); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, tc := range []struct {
		name string
		args []string
		want []string
	}{
		{"goals", nil, []string{"ID RUNS FAILED INPUT CACHED OUTPUT", "g 3 1 30 14 7", "h 1 0 5 2 1", "TOTAL 4 1 35 16 8"}},
		{"tasks", []string{"g"}, []string{"ID RUNS FAILED INPUT CACHED OUTPUT", "goal-review 0 0 0 0 0", "t 1 0 10 6 3", "z 2 1 20 8 4", "TOTAL 3 1 30 14 7"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			if err := usageOutput(ctx, s, tc.args, &out, ""); err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
			if len(lines) != len(tc.want) || strings.Contains(out.String(), "\t") {
				t.Fatalf("invalid table: %q", out.String())
			}
			for i, want := range tc.want {
				if got := strings.Join(strings.Fields(lines[i]), " "); got != want {
					t.Errorf("row %d: %q; want %q", i, got, want)
				}
			}
			code, text, stderr := invoke(t, t.TempDir(), append([]string{"usage", "--project", dir}, tc.args...)...)
			if code != 0 || text != out.String() || stderr != "" {
				t.Fatalf("usage command: %d %q %s", code, text, stderr)
			}
		})
	}
}

func assertRawRequests(t *testing.T, dir string, s *store.Store, id int64, payloads []string) {
	code, out, stderr := invoke(t, dir, "log", "g/t", "--raw")
	wantRaw := "run 1 g/t/a1/implement-r1 [running]\n" + strings.Join(payloads, "\n") + "\n"
	if code != 0 || out != wantRaw || stderr != "" {
		t.Fatalf("raw requests changed: %d %q %s", code, out, stderr)
	}
	events, err := s.Events(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	for i, event := range events {
		if event.Payload != payloads[i] {
			t.Fatalf("stored request changed: %q", event.Payload)
		}
	}
}

func assertRequestDeltas(t *testing.T, lines []string, prefix string, deltas [][]codex.Item) {
	for i, wantItems := range deltas {
		if !strings.HasPrefix(lines[i], prefix) {
			t.Fatalf("missing marker: %q", lines[i])
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal([]byte(strings.TrimPrefix(lines[i], prefix)), &fields); err != nil {
			t.Fatal(err)
		}
		want, err := json.Marshal(wantItems)
		if err != nil {
			t.Fatal(err)
		}
		if string(fields["Items"]) != string(want) || fields["Instructions"] != nil || string(fields["Model"]) != `"model"` || string(fields["Effort"]) != `"high"` || fields["Tools"] == nil {
			t.Fatalf("incorrect request delta: %s", lines[i])
		}
	}
}

func checkStatusAllDone(t *testing.T, s *store.Store) {
	ctx := context.Background()
	if err := s.Retry(ctx, graph.TaskRef{GoalID: "closed", ID: "t"}, "human"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"closed", "active"} {
		finishWaitsTask(t, s, graph.TaskRef{GoalID: id, ID: "t"})
	}
	var out bytes.Buffer
	if err := statusOutput(ctx, s, nil, &out); err != nil || !strings.Contains(out.String(), "진행 중인 Goal 없음\n숨긴 Goal: done 3 (--all)") || strings.Contains(out.String(), "MERGED_COMMIT") {
		t.Fatalf("all done: %s %v", &out, err)
	}
}

func checkStatusConsultHandover(t *testing.T, s *store.Store, want bool, reason string) {
	ctx := context.Background()
	task, err := s.Task(ctx, graph.TaskRef{GoalID: "g", ID: "t"})
	if err != nil {
		t.Fatal(err)
	}
	handed, err := engine.TaskHandedOver(ctx, s, task)
	if err != nil || handed != want {
		t.Fatalf("handover=%v want=%v err=%v", handed, want, err)
	}
	for _, all := range []bool{false, true} {
		var out bytes.Buffer
		if err := statusOutputAll(ctx, s, nil, all, &out); err != nil {
			t.Fatal(err)
		}
		count := strings.Count(out.String(), "g/t  escalate: "+reason+"\n")
		if count != 0 && !want || count != 1 && want {
			t.Fatalf("all=%v want handover=%v output=%s", all, want, &out)
		}
	}
}

func checkStatusFinishedSelection(t *testing.T, s *store.Store, dir string) {
	ctx := context.Background()
	var out bytes.Buffer
	if err := statusOutput(ctx, s, []string{"finished"}, &out); err != nil || !strings.Contains(out.String(), "finished/t") || strings.Contains(out.String(), "숨긴 Goal:") {
		t.Fatalf("selected done Goal: %s %v", &out, err)
	}
	code, text, stderr := invoke(t, dir, "status", "finished")
	if code != 0 || stderr != "" || !strings.Contains(text, "finished/t") {
		t.Fatal(code, text, stderr)
	}
}

func checkStatusGoalRows(t *testing.T, text, id string, visible bool) {
	if strings.Contains(text, id+"/t") != visible {
		t.Fatalf("visible=%v id=%s: %s", visible, id, text)
	}
	found := false
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 1 && strings.HasPrefix(fields[0], "G-") && fields[1] == id {
			found = true
		}
	}
	if found != visible {
		t.Fatalf("Goal visible=%v id=%s: %s", visible, id, text)
	}
}

func checkStatusGoalView(t *testing.T, s *store.Store, dir string, all bool) {
	var out bytes.Buffer
	if err := statusOutputAll(context.Background(), s, nil, all, &out, dir); err != nil {
		t.Fatal(err)
	}
	args := []string{"status"}
	if all {
		args = append(args, "--all")
	}
	code, text, stderr := invoke(t, dir, args...)
	if code != 0 || stderr != "" || text != out.String() {
		t.Fatalf("CLI all=%v: %d %q %s vs %q", all, code, text, stderr, out.String())
	}
	for _, id := range []string{"finished", "closed", "active"} {
		checkStatusGoalRows(t, text, id, all || id == "active")
	}
	if all && strings.Contains(text, "숨긴 Goal:") || !all && !strings.Contains(text, "숨긴 Goal: done 1 · closed 1 (--all)") {
		t.Fatal(text)
	}
}

func statusConsultDestinations(t *testing.T) {
	for _, to := range []string{"designer", "human", ""} {
		t.Run("to="+to, func(t *testing.T) {
			_, s := projectStore(t)
			ref := seedTask(t, s)
			consoleNeedsInput(t, s, ref, "Which?", 1)
			result := `{"action":"escalate","reason":"Choose"}`
			if to != "" {
				result = `{"action":"escalate","reason":"Choose","to":"` + to + `"}`
			}
			finishConsoleMaestro(t, s, ref.ID, result)
			checkStatusConsultHandover(t, s, to != "designer", "Choose")
		})
	}
}

func statusConsultLimit(t *testing.T) {
	_, s := projectStore(t)
	ref := seedTask(t, s)
	consoleNeedsInput(t, s, ref, "Which?", 1)
	for i := 0; i < 2; i++ {
		origin := noticeDesignerEscalate(t, s)
		checkStatusConsultHandover(t, s, false, "Design choice")
		id := startNoticeConsult(t, s, origin)
		finishNoticeConsult(t, s, id)
		checkStatusConsultHandover(t, s, false, "Design choice")
	}
	noticeDesignerEscalate(t, s)
	checkStatusConsultHandover(t, s, true, "Design choice")
}
