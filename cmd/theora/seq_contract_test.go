package main

import (
	"context"
	"fmt"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"strings"
	"testing"
	"time"
)

func caseSeqArgumentPrefersSlug(t *testing.T) {
	testHome(t)
	projectHome(t)
	dir, s := projectStore(t)

	for i := 1; i <= 4; i++ {
		addSeqGoal(t, s, fmt.Sprintf(`{"id":"f%d","title":"f","spec":"s","tasks":[{"id":"t","title":"t","spec":"s","touches":["t.txt"]}]}`, i))
	}
	addSeqGoal(t, s, `{"id":"num","title":"number","spec":"s","tasks":[{"id":"t","title":"t","spec":"s","touches":["t.txt"]}]}`)
	addSeqGoal(t, s, `{"id":"g-8","title":"slug","spec":"s","tasks":[{"id":"t","title":"t","spec":"s","touches":["t.txt"]}]}`)
	for _, test := range []struct{ arg, want string }{{"g-8", "g-8"}, {"G-8", "num"}} {
		code, out, stderr := invoke(t, dir, "status", test.arg)
		out = strings.SplitN(out, "\n", 3)[2]
		if code != 0 || stderr != "" || strings.Fields(strings.Split(out, "\n")[1])[1] != test.want {
			t.Fatal(test, code, out, stderr)
		}
	}
	if code, _, stderr := invoke(t, dir, "goal", "close", "g-8", "slug closed"); code != 0 {
		t.Fatal(code, stderr)
	}
	slug, err := s.Task(context.Background(), graph.TaskRef{GoalID: "g-8", ID: "t"})
	number, numberErr := s.Task(context.Background(), graph.TaskRef{GoalID: "num", ID: "t"})
	if err != nil || numberErr != nil || slug.BlockedReason != "closed: slug closed" || number.Status != graph.ReadyStatus {
		t.Fatal(slug, number, err, numberErr)
	}
	if code, _, stderr := invoke(t, dir, "goal", "close", "G-8", "number closed"); code != 0 {
		t.Fatal(code, stderr)
	}
	number, err = s.Task(context.Background(), graph.TaskRef{GoalID: "num", ID: "t"})
	if err != nil || number.BlockedReason != "closed: number closed" {
		t.Fatal(number, err)
	}
}

func caseSeqArguments(t *testing.T) {
	testHome(t)
	projectHome(t)
	dir, s := projectStore(t)
	addSeqGoal(t, s, `{"id":"g","title":"goal","spec":"s","tasks":[{"id":"t","title":"task","spec":"s","touches":["t.txt"]},{"id":"u","title":"second","spec":"s","touches":["u.txt"]}]}`)
	seedRun(t, s, "implement", 1)
	for _, pair := range [][2][]string{
		{{"status", "G-1"}, {"status", "theora-designer"}},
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
	for _, args := range [][]string{{"status", "G-99"}, {"usage", "g-99"}, {"goal", "close", "G-99", "why"}, {"log", "T-99"}, {"task", "reopen", "T-99"}, {"task", "tell", "T-99", "yes"}} {
		code, out, stderr := invoke(t, dir, args...)
		kind, label := "task", "T-99"
		if args[0] == "status" || args[0] == "usage" || args[0] == "goal" {
			kind, label = "goal", "G-99"
		}
		if code != 2 || out != "" || !strings.Contains(stderr, "unknown "+kind+" "+label) {
			t.Fatal(args, code, out, stderr)
		}
	}
	for _, action := range []string{"reopen", "tell"} {
		t.Run(action, func(t *testing.T) { seqTaskAction(t, action) })
	}
}

func addSeqGoal(t *testing.T, s *store.Store, data string) {
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(context.Background(), goal, tasks, edges); err != nil {
		t.Fatal(err)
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
		if err := s.FinishRun(context.Background(), id, "failed", graph.GateFailed, `{}`, store.Usage{}, time.Date(2026, 1, 1, 0, 1, 0, 0, time.UTC)); err != nil {
			t.Fatal(err)
		}
		compareSQL(t, compareDB(t, dir), "UPDATE tasks SET status='blocked',blocked_reason=? WHERE goal_id=? AND id=?", string(graph.GateFailed), "g", "u")
		if action == "reopen" {
			transitionTask(t, s, ref, graph.Event{Kind: graph.Close, Reason: "replaced"})
		}
		label := "g/u"
		if numbered {
			label = "t-5"
		}
		args := []string{"task", action, label}
		if action == "tell" {
			args = append(args, "yes")
		}
		code, _, stderr := invoke(t, dir, args...)
		if code != 0 || stderr != "" {
			t.Fatal(args, code, stderr)
		}
		task, err := s.Task(context.Background(), ref)
		compareEqual(t, err, nil)
		var value string
		if action == "tell" {
			inputs, inputErr := s.TaskInputHistory(context.Background(), ref)
			compareEqual(t, inputErr, nil)
			if len(inputs) == 0 {
				t.Fatal("missing task input")
			}
			last := inputs[len(inputs)-1]
			value = last.Kind + "/" + last.Body
		} else {
			events, eventErr := s.Events(context.Background(), id)
			compareEqual(t, eventErr, nil)
			if len(events) == 0 {
				t.Fatal("missing action event")
			}
			value = events[len(events)-1].Payload
		}
		states = append(states, fmt.Sprintf("%s/%d/%s", task.Status, task.Attempt, value))
	}
	if states[0] != states[1] {
		t.Fatal(states)
	}
}
