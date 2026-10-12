package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func addSeqGoal(t *testing.T, s *store.Store, data string) {
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(context.Background(), goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
}

func TestStatusShowsSeq(t *testing.T) {
	dir, s := projectStore(t)
	seedTask(t, s)
	code, out, stderr := invoke(t, dir, "status")
	out = strings.TrimPrefix(out, "실행 상태: 실행 중\n") // The table follows the new control heading.
	lines := strings.Split(out, "\n")
	if code != 0 || stderr != "" || len(lines) < 3 || strings.Fields(lines[0])[0] != "NO" || strings.Fields(lines[1])[0] != "G-4" || strings.Fields(lines[2])[0] != "T-4" {
		t.Fatal(code, out, stderr)
	}
}

func TestSeqArguments(t *testing.T) {
	dir, s := projectStore(t)
	addSeqGoal(t, s, `{"id":"g","title":"goal","spec":"s","tasks":[{"id":"t","title":"task","spec":"s","touches":["t.txt"]},{"id":"u","title":"second","spec":"s","touches":["u.txt"]}]}`)
	seedRun(t, s, "implement", 1)
	for _, pair := range [][2][]string{
		{{"status", "G-1"}, {"status", "theora-briefer"}},
		{{"status", "g-4"}, {"status", "g"}},
		{{"usage", "G-4"}, {"usage", "g"}},
		{{"log", "t-4"}, {"log", "g/t"}},
	} {
		lc, lo, le := invoke(t, dir, pair[0]...)
		rc, ro, re := invoke(t, dir, pair[1]...)
		if lc != rc || lo != ro || (le == "") != (re == "") {
			t.Fatalf("%v: %d %q %s vs %v: %d %q %s", pair[0], lc, lo, le, pair[1], rc, ro, re)
		}
	}
	for _, args := range [][]string{{"status", "G-99"}, {"usage", "g-99"}, {"goal", "close", "G-99", "why"}, {"log", "T-99"}, {"task", "retry", "T-99"}, {"task", "answer", "T-99", "yes"}, {"task", "tell", "T-99", "yes"}} {
		code, out, stderr := invoke(t, dir, args...)
		kind, label := "task", "T-99"
		if args[0] == "status" || args[0] == "usage" || args[0] == "goal" {
			kind, label = "goal", "G-99"
		}
		if code != 2 || out != "" || !strings.Contains(stderr, "unknown "+kind+" "+label) {
			t.Fatal(args, code, out, stderr)
		}
	}
	for _, action := range []string{"retry", "answer", "tell"} {
		t.Run(action, func(t *testing.T) { seqTaskAction(t, action) })
	}
}

func seqTaskAction(t *testing.T, action string) {
	var states []string
	for _, numbered := range []bool{true, false} {
		dir, s := projectStore(t)
		addSeqGoal(t, s, `{"id":"g","title":"goal","spec":"s","tasks":[{"id":"t","title":"task","spec":"s","touches":["t.txt"]},{"id":"u","title":"second","spec":"s","touches":["u.txt"]}]}`)
		ref := graph.TaskRef{GoalID: "g", ID: "u"}
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
		id, err := s.StartRun(context.Background(), store.Run{GoalID: "g", TaskID: "u", Attempt: 1, Round: 1, Stage: "implement", StartedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.FinishRun(context.Background(), id, "failed", graph.NeedsInput, `{}`, store.Usage{}, time.Date(2026, 1, 1, 0, 1, 0, 0, time.UTC)); err != nil {
			t.Fatal(err)
		}
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.NeedsInput, Question: "which?", MaxAttempts: 1})
		label := "g/u"
		if numbered {
			label = "t-5"
		}
		args := []string{"task", action, label}
		if action != "retry" {
			args = append(args, "yes")
		}
		code, _, stderr := invoke(t, dir, args...)
		if code != 0 || stderr != "" {
			t.Fatal(args, code, stderr)
		}
		task, err := s.Task(context.Background(), ref)
		events, eventErr := s.Events(context.Background(), id)
		if err != nil || eventErr != nil || len(events) == 0 {
			t.Fatal(task, events, err, eventErr)
		}
		states = append(states, fmt.Sprintf("%s/%d/%s", task.Status, task.Attempt, events[len(events)-1].Payload))
	}
	if states[0] != states[1] {
		t.Fatal(states)
	}
}

func TestSeqArgumentPrefersSlug(t *testing.T) {
	dir, s := projectStore(t)
	// Three reserved Goals plus three fixtures put num at G-7, matching the slug.
	for i := 1; i <= 3; i++ {
		addSeqGoal(t, s, fmt.Sprintf(`{"id":"f%d","title":"f","spec":"s","tasks":[{"id":"t","title":"t","spec":"s","touches":["t.txt"]}]}`, i))
	}
	addSeqGoal(t, s, `{"id":"num","title":"number","spec":"s","tasks":[{"id":"t","title":"t","spec":"s","touches":["t.txt"]}]}`)
	addSeqGoal(t, s, `{"id":"g-7","title":"slug","spec":"s","tasks":[{"id":"t","title":"t","spec":"s","touches":["t.txt"]}]}`)
	for _, test := range []struct{ arg, want string }{{"g-7", "g-7"}, {"G-7", "num"}} {
		code, out, stderr := invoke(t, dir, "status", test.arg)
		out = strings.TrimPrefix(out, "실행 상태: 실행 중\n") // Keep the slug assertions on the table.
		if code != 0 || stderr != "" || strings.Fields(strings.Split(out, "\n")[1])[1] != test.want {
			t.Fatal(test, code, out, stderr)
		}
	}
	if code, _, stderr := invoke(t, dir, "goal", "close", "g-7", "slug closed"); code != 0 {
		t.Fatal(code, stderr)
	}
	slug, err := s.Task(context.Background(), graph.TaskRef{GoalID: "g-7", ID: "t"})
	number, numberErr := s.Task(context.Background(), graph.TaskRef{GoalID: "num", ID: "t"})
	if err != nil || numberErr != nil || slug.BlockedReason != "closed: slug closed" || number.Status != graph.ReadyStatus {
		t.Fatal(slug, number, err, numberErr)
	}
	if code, _, stderr := invoke(t, dir, "goal", "close", "G-7", "number closed"); code != 0 {
		t.Fatal(code, stderr)
	}
	number, err = s.Task(context.Background(), graph.TaskRef{GoalID: "num", ID: "t"})
	if err != nil || number.BlockedReason != "closed: number closed" {
		t.Fatal(number, err)
	}
}

func TestTelegramUsesSeq(t *testing.T) {
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	ref, _ := telegramAsked(t, s)
	maestro := telegramEscalate(t, s)
	seedStatusFixGoal(t, s, "done")
	if err := b.notify(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	task, err := s.Task(context.Background(), ref)
	goal, goalErr := s.Goal(context.Background(), "fix-7-1")
	if err != nil || goalErr != nil {
		t.Fatal(err, goalErr)
	}
	askText := fmt.Sprintf("❓ T-%d | %s\n", task.Seq, task.Title)
	doneText := fmt.Sprintf("✅ G-%d | %s 완료 (1 Tasks)", goal.Seq, goal.Title)
	var asked, done bool
	for _, send := range api.sends {
		text, _ := send["text"].(string)
		asked = asked || strings.HasPrefix(text, askText)
		done = done || text == doneText
	}
	inputKey, err := s.HasTelegramMessage(context.Background(), fmt.Sprintf("input:%s/%s:%d", ref.GoalID, ref.ID, maestro))
	goalKey, goalErr := s.HasTelegramMessage(context.Background(), "goal:fix-7-1")
	if !asked || !done || !inputKey || !goalKey || err != nil || goalErr != nil {
		t.Fatal(api.sends, inputKey, goalKey, err, goalErr)
	}
}

func TestSnapshotCarriesSeq(t *testing.T) {
	dir, s := projectStore(t)
	addSeqGoal(t, s, `{"id":"g","title":"short","summary":"longer description","spec":"s","tasks":[{"id":"a","title":"first","spec":"s","touches":["a.txt"]},{"id":"b","title":"second","spec":"s","touches":["b.txt"],"deps":["a"]},{"id":"c","title":"third","spec":"s","touches":["c.txt"],"deps":["b"]}]}`)
	ref := graph.TaskRef{GoalID: "g", ID: "a"}
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "abc"})
	var snap struct {
		Goals []consoleRow `json:"goals"`
		Tasks []consoleRow `json:"tasks"`
	}
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/snapshot")), &snap); err != nil {
		t.Fatal(err)
	}
	if len(snap.Goals) != 1 || snap.Goals[0]["seq"] != float64(4) || snap.Goals[0]["summary"] != "longer description" || len(snap.Tasks) != 3 || snap.Tasks[0]["seq"] != float64(5) {
		t.Fatal(snap)
	}
	var detail struct {
		Seq     int          `json:"seq"`
		Related []consoleRow `json:"related"`
	}
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/task/g/b")), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Seq != 5 || len(detail.Related) != 3 {
		t.Fatal(detail)
	}
	for i, want := range []consoleRow{{"goal": "g", "id": "a", "seq": float64(4), "title": "first", "status": "done"}, {"goal": "g", "id": "c", "seq": float64(6), "title": "third", "status": "pending"}} {
		for key, value := range want {
			if detail.Related[i][key] != value {
				t.Fatal(detail.Related)
			}
		}
	}
	assertDoneSeq(t, s, dir)
}

func assertDoneSeq(t *testing.T, s *store.Store, dir string) {
	var done struct {
		Rows []consoleRow `json:"rows"`
	}
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/done")), &done); err != nil {
		t.Fatal(err)
	}
	if len(done.Rows) != 1 || done.Rows[0]["seq"] != float64(4) || done.Rows[0]["id"] != "a" {
		t.Fatal(done)
	}
}
