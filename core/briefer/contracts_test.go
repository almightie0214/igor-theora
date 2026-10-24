package briefer

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "theora-test-home-")
	if err != nil {
		panic(err)
	}
	for _, key := range []string{"HOME", "USERPROFILE"} {
		if err := os.Setenv(key, home); err != nil {
			panic(err)
		}
	}
	code := m.Run()
	if err := os.RemoveAll(home); err != nil {
		println(err.Error())
		code = 1
	}
	os.Exit(code)
}

func TestBriefPacket(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"BriefPacketGoalOutcomes", checkBriefPacketGoalOutcomes},
		{"PacketWithoutEngine", checkPacketWithoutEngine},
		{"PacketHumanMaestroNotices", checkPacketHumanMaestroNotices},
	} {
		t.Run(tc.name, tc.run)
	}
}

func TestBriefReads(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"TaskWaitsForOtherGoal", checkTaskWaitsForOtherGoal},
		{"LogKeepsTaskExecutionAfterCurateAndLand", checkLogKeepsTaskExecutionAfterCurateAndLand},
	} {
		t.Run(tc.name, tc.run)
	}
}

func TestBriefTell(t *testing.T) {
	t.Parallel()
	s := newTaskStore(t)
	ctx := context.Background()
	wakes := 0
	actions := Actions{Ctx: ctx, Store: s, ID: 7, Wake: func() { wakes++ }}
	if _, err := actions.Tell("g1/t1", "instruction"); !errors.Is(err, store.ErrTellNotStarted) || wakes != 0 {
		t.Fatalf("unstarted tell: %v, wakes=%d", err, wakes)
	}
	now := time.Date(2026, 10, 10, 3, 0, 0, 0, time.UTC)
	id, err := s.StartRun(ctx, store.Run{GoalID: "g1", TaskID: "t1", Stage: "implement", Attempt: 1, StartedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"전달했습니다", "이미 전달됨"} {
		text, err := actions.Tell("g1/t1", "원문 지시")
		if err != nil || text != want || wakes != 1 {
			t.Fatalf("tell %d: %q, %v, wakes=%d", i, text, err, wakes)
		}
	}
	for _, target := range []string{store.BriefGoal + "/" + store.BriefTask, "invalid", "g1/absent"} {
		if _, err := actions.Tell(target, "instruction"); err == nil || wakes != 1 {
			t.Fatalf("rejected tell %q: %v, wakes=%d", target, err, wakes)
		}
	}
	if _, err := actions.Tell("g1/t1", ""); !errors.Is(err, store.ErrTellEmpty) || wakes != 1 {
		t.Fatalf("empty tell: %v, wakes=%d", err, wakes)
	}
	checkTellMessage(t, ctx, s, id)
}

func TestEventSummary(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"BriefEventSummaryCommand", checkBriefEventSummaryCommand},
		{"BriefEventSummaryCommandInputs", checkBriefEventSummaryCommandInputs},
	} {
		t.Run(tc.name, tc.run)
	}
}

func checkLogKeepsTaskExecutionAfterCurateAndLand(t *testing.T) {
	t.Parallel()
	s := newTaskStore(t)
	b := Actions{Ctx: context.Background(), Store: s}
	writeTaskLogStage(t, s, "implement", 1, "old attempt", false)
	writeTaskLogStage(t, s, "implement", 2, "implement marker", false)
	writeTaskLogStage(t, s, "curate", 0, "digest marker", false)
	writeTaskLogStage(t, s, "land", 1, "landing marker", false)
	writeTaskLogStage(t, s, "review", 2, "review marker", false)
	writeTaskLogStage(t, s, "merge", 2, "merge marker", false)
	before, err := b.Log("g1/t1", 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, marker := range []string{"implement marker", "review marker", "merge marker"} {
		if !strings.Contains(before, marker) {
			t.Fatalf("Task log lost %s: %s", marker, before)
		}
	}
	for _, marker := range []string{"old attempt", "digest marker", "landing marker"} {
		if strings.Contains(before, marker) {
			t.Fatalf("Task log includes %s: %s", marker, before)
		}
	}
	for _, row := range []struct {
		stage   string
		attempt int
		failed  bool
	}{
		{"curate", 0, false}, {"curate", 0, true}, {"land", 1, false}, {"land", 1, true},
	} {
		writeTaskLogStage(t, s, row.stage, row.attempt, "auxiliary marker", row.failed)
		got, err := b.Log("g1/t1", 100)
		if err != nil || got != before {
			t.Fatalf("after %s failed=%t: %s %v; want %s", row.stage, row.failed, got, err, before)
		}
	}
}

func writeTaskLogStage(t *testing.T, s *store.Store, stage string, attempt int, marker string, failed bool) {
	ctx := context.Background()
	at := time.Date(2026, 10, 11, 0, 0, 0, 0, time.UTC)
	id, err := s.StartRun(ctx, store.Run{GoalID: "g1", TaskID: "t1", Attempt: attempt, Stage: stage, StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(ctx, id, "note", `{"message":"`+marker+`"}`, at); err != nil {
		t.Fatal(err)
	}
	status, cause := "succeeded", graph.Failure("")
	if failed {
		status, cause = "failed", graph.InternalError
	}
	if err := s.FinishRun(ctx, id, status, cause, `{}`, store.Usage{}, at); err != nil {
		t.Fatal(err)
	}
}

func checkBriefEventSummaryCommand(t *testing.T) {
	t.Parallel()
	result := gate.CommandResult{
		Argv:   []string{"go", "test", "./..."},
		Stdout: []byte("first output line\nsecond output line\n"),
		Stderr: []byte("private error output\n"),
	}
	for _, tc := range []struct {
		exit        int
		duration    time.Duration
		label, text string
	}{
		{0, 123*time.Second + 400*time.Millisecond, "결과", "go test ./... · exit 0 · 2m3s"},
		{1, 123 * time.Second, "실패", "go test ./... · exit 1 · 2m3s"},
		{0, 0, "결과", "go test ./... · exit 0"},
	} {
		result.ExitCode, result.Duration = tc.exit, tc.duration
		payload, err := json.Marshal(result)
		if err != nil {
			t.Fatal(err)
		}
		label, text := EventSummary(store.Event{Kind: "tool_result", Payload: string(payload)})
		if label != tc.label || text != tc.text {
			t.Fatalf("%s: %q %q; want %q %q", payload, label, text, tc.label, tc.text)
		}
		for _, output := range [][]byte{result.Stdout, result.Stderr} {
			if strings.Contains(text, strings.SplitN(string(output), "\n", 2)[0]) || strings.Contains(text, base64.StdEncoding.EncodeToString(output)) {
				t.Fatal("command summary contains output", text)
			}
		}
	}
}

func checkBriefEventSummaryCommandInputs(t *testing.T) {
	t.Parallel()
	cases := []struct{ payload, label, text string }{
		{`{"Argv":["go","test","./..."],"ExitCode":0,"Duration":1600000000,"Stdout":"c2VjcmV0","Stderr":"private"}`, "결과", "go test ./... · exit 0 · 2s"},
		{`{"Argv":["go","vet"],"ExitCode":2,"Duration":0}`, "실패", "go vet · exit 2"},
		{`{"Argv":["false"],"ExitCode":-1,"Duration":-1000000000}`, "실패", "false · exit -1"},
		{`{"Argv":[],"ExitCode":0,"Duration":1}`, "결과", " · exit 0 · 0s"},
		{`{"Argv":["echo"],"ExitCode":0}`, "결과", "echo · exit 0"},
		{`{"output":"line one\nline two"}`, "결과", "line one · 17자"},
		{`{"stdout":"ok\n","stderr":"warning"}`, "결과", "ok · 10자"},
		{`{"Argv":["go"],"ExitCode":0,"Duration":"slow"}`, "결과", "go · exit 0"},
	}
	for _, tc := range cases {
		label, text := EventSummary(store.Event{Kind: "tool_result", Payload: tc.payload})
		if label != tc.label || text != tc.text {
			t.Fatalf("%s: %q %q; want %q %q", tc.payload, label, text, tc.label, tc.text)
		}
	}
	for _, payload := range []string{
		`{`, `null`, `{"Argv":["go"]}`, `{"ExitCode":0}`,
		`{"Argv":null,"ExitCode":0}`, `{"Argv":[null],"ExitCode":0}`,
		`{"Argv":[1],"ExitCode":0}`, `{"Argv":"go test","ExitCode":0}`,
		`{"Argv":["go"],"ExitCode":null}`, `{"Argv":["go"],"ExitCode":"0"}`,
		`{"Argv":["go"],"ExitCode":0.5}`, `{"result":{"Argv":["go"],"ExitCode":0}}`,
	} {
		label, text := EventSummary(store.Event{Kind: "tool_result", Payload: payload})
		old := briefToolText(payload)
		if label != "결과" || text != briefCut(strings.SplitN(old, "\n", 2)[0], 160)+" · "+strconv.Itoa(utf8.RuneCountInString(old))+"자" {
			t.Fatalf("non-command changed: %s: %q %q", payload, label, text)
		}
	}
	payload, err := json.Marshal(map[string]any{"Argv": []string{strings.Repeat("한😀", 100)}, "ExitCode": 1})
	if err != nil {
		t.Fatal(err)
	}
	label, text := EventSummary(store.Event{Kind: "tool_result", Payload: string(payload)})
	if label != "실패" || !utf8.ValidString(text) || utf8.RuneCountInString(text) > 160 || !strings.HasSuffix(text, "…") {
		t.Fatal(label, text)
	}
}

func newTaskStore(t *testing.T) *store.Store {
	s, err := store.Open(filepath.Join(t.TempDir(), "briefer.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	task := graph.Task{GoalID: "g1", ID: "t1", Title: "Work", Spec: "Do work", Status: graph.ReadyStatus}
	if err := s.AddGoal(context.Background(), graph.Goal{ID: "g1", Title: "Goal", Spec: "Goal spec"}, []graph.Task{task}, nil); err != nil {
		t.Fatal(err)
	}
	return s
}

func checkBriefPacketGoalOutcomes(t *testing.T) {
	t.Parallel()
	s := newTaskStore(t)
	ctx := context.Background()
	now := time.Date(2026, 10, 13, 12, 0, 0, 0, time.UTC)
	for _, goal := range []graph.Goal{
		{ID: "g2", Title: "결과 있는 Goal", Spec: "Goal spec", Summary: "원하는 결과가 성립한다"},
		{ID: "g3", Title: "Finished Goal", Spec: "Goal spec", Summary: "Finished result"},
		{ID: "g4", Title: "Closed Goal", Spec: "Goal spec", Summary: "Closed result"},
	} {
		task := graph.Task{GoalID: goal.ID, ID: "t1", Title: "Work", Spec: "Do work", Status: graph.ReadyStatus}
		if err := s.AddGoal(ctx, goal, []graph.Task{task}, nil); err != nil {
			t.Fatal(err)
		}
	}
	task := graph.Task{GoalID: "g3", ID: "t1", Status: graph.ReadyStatus}
	for _, event := range []graph.Event{{Kind: graph.AttemptStarted}, {Kind: graph.AttemptMerged, Commit: "commit"}} {
		tr, err := graph.Next(task, event)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.ApplyTransition(ctx, graph.TaskRef{GoalID: task.GoalID, ID: task.ID}, tr, now); err != nil {
			t.Fatal(err)
		}
		task.Status, task.Attempt = tr.To, tr.Attempt
	}
	if _, err := s.CloseGoal(ctx, "g4", "No longer needed", "human"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Task(ctx, graph.TaskRef{GoalID: store.BriefGoal, ID: "briefer"}); err != nil {
		t.Fatal("reserved Goal fixture:", err)
	}
	packet, err := Packet(ctx, s, PacketInput{Now: now})
	if err != nil {
		t.Fatal(err)
	}
	start, end := strings.Index(packet, "# Goal outcomes\n"), strings.Index(packet, "# Snapshot\n")
	if start < 0 || end <= start {
		t.Fatalf("Goal outcomes must precede Snapshot:\n%s", packet)
	}
	want := "# Goal outcomes\ng1\tGoal\t-\ng2\t결과 있는 Goal\t원하는 결과가 성립한다\n\n"
	if got := packet[start:end]; got != want {
		t.Fatalf("Goal outcomes = %q; want %q", got, want)
	}
	for _, absent := range []string{"g3", "g4", "theora-briefer", "theora-babysitter", "theora-designer"} {
		if strings.Contains(packet, absent) {
			t.Errorf("packet contains excluded Goal %q:\n%s", absent, packet)
		}
	}
	wantSnapshot := "# Snapshot\nID\tSTATUS\tATTEMPT\tSTAGE\tBLOCKED_REASON\tMERGED_COMMIT\n" +
		"g1\topen\t-\t-\t-\t-\ng1/t1\tready\t0\t-\t\"\"\t\"\"\n" +
		"g2\topen\t-\t-\t-\t-\ng2/t1\tready\t0\t-\t\"\"\t\"\"\n"
	if !strings.HasPrefix(packet[end:], wantSnapshot) {
		t.Fatalf("Snapshot format changed:\n%s", packet[end:])
	}
}

func checkPacketWithoutEngine(t *testing.T) {
	t.Parallel()
	s := newTaskStore(t)
	ctx := context.Background()
	now := time.Date(2026, 10, 10, 12, 34, 56, 0, time.FixedZone("fixture", 9*60*60))
	id, err := s.StartRun(ctx, store.Run{GoalID: "g1", TaskID: "t1", Stage: "maestro", StartedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(ctx, id, "succeeded", "", `{"action":"escalate","reason":"Ask human"}`, store.Usage{}, now); err != nil {
		t.Fatal(err)
	}
	calls := 0
	in := PacketInput{Briefing: store.Briefing{ChatID: 42, Text: "Question"}, Now: now, State: `{"x":1}`}
	in.HandedOver = func(gotCtx context.Context, task graph.Task) (bool, error) {
		calls++
		if gotCtx != ctx || task.GoalID != "g1" || task.ID != "t1" {
			t.Fatalf("handover arguments: %v %+v", gotCtx, task)
		}
		return true, nil
	}
	packet, err := Packet(ctx, s, in)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# Briefing\nQuestion", "Now: 2026-10-10T03:34:56Z", `run.state: {"x":1}`, "g1/t1\tready\t0\t-\t\"\"\t\"\"\n", "g1/t1 escalate Ask human limit=false\n", "# Finish"} {
		if !strings.Contains(packet, want) {
			t.Fatalf("packet missing %q:\n%s", want, packet)
		}
	}
	if calls != 1 {
		t.Fatalf("handover calls = %d; want 1", calls)
	}
	in.HandedOver = func(context.Context, graph.Task) (bool, error) { return false, nil }
	packet, err = Packet(ctx, s, in)
	if err != nil || strings.Contains(packet, "Ask human") {
		t.Fatalf("hidden handover: %s, %v", packet, err)
	}
	cause := errors.New("handover unavailable")
	in.HandedOver = func(context.Context, graph.Task) (bool, error) { return false, cause }
	if packet, err := Packet(ctx, s, in); packet != "" || !errors.Is(err, cause) {
		t.Fatalf("handover error: %q, %v", packet, err)
	}
}

func checkPacketHumanMaestroNotices(t *testing.T) {
	for _, limit := range []bool{false, true} {
		t.Run(strconv.FormatBool(limit), func(t *testing.T) {
			s := newTaskStore(t)
			ctx := context.Background()
			now := time.Date(2026, 10, 10, 12, 0, 0, 0, time.UTC)
			ref := graph.TaskRef{GoalID: "g1", ID: "t1"}
			blocking := newBriefQuestion(t, s, now)
			for _, result := range []string{
				`{"action":"escalate","to":"human","reason":"Human decision H"}`,
				`{"action":"escalate","to":"designer","reason":"Designer decision D"}`,
			} {
				id, err := s.StartRun(ctx, store.Run{GoalID: ref.GoalID, TaskID: ref.ID, Stage: "maestro", StartedAt: now})
				if err != nil {
					t.Fatal(err)
				}
				if err := s.FinishRun(ctx, id, "succeeded", "", result, store.Usage{}, now); err != nil {
					t.Fatal(err)
				}
			}
			if limit {
				if err := s.AppendEvent(ctx, blocking.ID, "note", `{"maestro":"limit reached"}`, now); err != nil {
					t.Fatal(err)
				}
			}
			handed, err := s.MaestroHandedOver(ctx, blocking)
			if err != nil || !handed {
				t.Fatalf("prior human handover: %t, %v", handed, err)
			}
			packet, err := Packet(ctx, s, PacketInput{Now: now, HandedOver: func(ctx context.Context, task graph.Task) (bool, error) {
				return s.MaestroHandedOver(ctx, blocking)
			}})
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(packet, "Designer decision D") || strings.Contains(packet, "Human decision H") || strings.Contains(packet, "escalate") {
				t.Fatalf("non-human notice leaked into packet:\n%s", packet)
			}
			if !strings.Contains(packet, "needs_input: Choose a path?") || strings.Contains(packet, "g1/t1   limit=true\n") != limit {
				t.Fatalf("question or independent limit missing (limit=%t):\n%s", limit, packet)
			}
		})
	}
}

func newBriefQuestion(t *testing.T, s *store.Store, now time.Time) store.Run {
	ctx := context.Background()
	ref := graph.TaskRef{GoalID: "g1", ID: "t1"}
	for _, event := range []graph.Event{{Kind: graph.AttemptStarted}, {Kind: graph.AttemptFailed, Failure: graph.NeedsInput, Question: "Choose a path?", MaxAttempts: 1}} {
		task, err := s.Task(ctx, ref)
		if err != nil {
			t.Fatal(err)
		}
		tr, err := graph.Next(task, event)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.ApplyTransition(ctx, ref, tr, now); err != nil {
			t.Fatal(err)
		}
	}
	blocking := store.Run{GoalID: ref.GoalID, TaskID: ref.ID, Stage: "implement", Attempt: 1, StartedAt: now}
	var err error
	blocking.ID, err = s.StartRun(ctx, blocking)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(ctx, blocking.ID, "failed", graph.NeedsInput, `{}`, store.Usage{}, now); err != nil {
		t.Fatal(err)
	}
	return blocking
}

func checkTaskWaitsForOtherGoal(t *testing.T) {
	t.Parallel()
	s := newTaskStore(t)
	ctx := context.Background()
	task := graph.Task{GoalID: "g2", ID: "t1", Title: "Second", Spec: "Second", Status: graph.Pending}
	if err := s.AddGoal(ctx, graph.Goal{ID: "g2", Title: "Second", Spec: "Second"}, []graph.Task{task}, []graph.Edge{{GoalID: "g2", FromGoal: "g1", From: "t1", To: "t1"}}); err != nil {
		t.Fatal(err)
	}
	actions := Actions{Ctx: ctx, Store: s}
	for _, done := range []bool{false, true} {
		if done {
			finishSource(t, s, graph.TaskRef{GoalID: "g1", ID: "t1"})
		}
		text, err := actions.Task("g2/t1")
		if err != nil {
			t.Fatal(err)
		}
		var view struct{ Before, After, Deps []string }
		if err := json.Unmarshal([]byte(text), &view); err != nil {
			t.Fatal(err)
		}
		want := []string{"g1/t1"}
		if done {
			want = []string{}
		}
		if !reflect.DeepEqual(view.Before, []string{"g1/t1"}) || !reflect.DeepEqual(view.Deps, want) || len(view.After) != 0 {
			t.Fatalf("done=%v view=%+v", done, view)
		}
		text, err = actions.Task("g1/t1")
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(text), &view); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(view.After, []string{"g2/t1"}) || len(view.Before) != 0 || len(view.Deps) != 0 {
			t.Fatalf("source: %+v", view)
		}
	}
}

func finishSource(t *testing.T, s *store.Store, ref graph.TaskRef) {
	ctx := context.Background()
	for _, event := range []graph.Event{{Kind: graph.AttemptStarted}, {Kind: graph.AttemptMerged, Commit: "merged"}} {
		source, err := s.Task(ctx, ref)
		if err != nil {
			t.Fatal(err)
		}
		tr, err := graph.Next(source, event)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.ApplyTransition(ctx, ref, tr, time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC)); err != nil {
			t.Fatal(err)
		}
	}
}

func checkTellMessage(t *testing.T, ctx context.Context, s *store.Store, id int64) {
	events, err := s.OperatorMessages(ctx, graph.TaskRef{GoalID: "g1", ID: "t1"})
	if err != nil || len(events) != 1 || events[0].RunID != id {
		t.Fatalf("operator messages: %+v, %v", events, err)
	}
	var note struct {
		Message map[string]string `json:"operator_message"`
	}
	if err := json.Unmarshal([]byte(events[0].Payload), &note); err != nil {
		t.Fatal(err)
	}
	if note.Message["text"] != "원문 지시" || note.Message["key"] != "briefing:7" || note.Message["by"] != "human" || note.Message["via"] != "telegram" {
		t.Fatalf("operator message: %+v", note)
	}
}
