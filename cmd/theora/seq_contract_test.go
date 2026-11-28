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
		addSeqGoal(t, s, fmt.Sprintf(`{"title":"f%d","spec":"s","tasks":[{"title":"t","spec":"s","touches":["t.txt"]}]}`, i))
	}
	addSeqGoal(t, s, `{"title":"number","spec":"s","tasks":[{"title":"t","spec":"s","touches":["t.txt"]}]}`)
	for _, arg := range []string{"g-5", "G-5"} {
		code, out, stderr := invoke(t, dir, "status", arg)
		out = strings.SplitN(out, "\n", 3)[2]
		if code != 0 || stderr != "" || strings.Fields(strings.Split(out, "\n")[1])[1] != "number" {
			t.Fatal(arg, code, out, stderr)
		}
	}
	if code, _, stderr := invoke(t, dir, "status", "num"); code != 2 || !strings.Contains(stderr, "unknown goal num") {
		t.Fatal(code, stderr)
	}
	if code, _, stderr := invoke(t, dir, "goal", "close", "g-5", "number closed"); code != 0 {
		t.Fatal(code, stderr)
	}
	number, err := s.Task(context.Background(), graph.TaskRef{GoalID: "G-5", ID: "T-5"})
	if err != nil || number.BlockedReason != "closed: number closed" {
		t.Fatal(number, err)
	}
}

func caseSeqArguments(t *testing.T) {
	testHome(t)
	projectHome(t)
	dir, s := projectStore(t)
	addSeqGoal(t, s, `{"title":"goal","spec":"s","tasks":[{"title":"task","spec":"s","touches":["t.txt"]},{"title":"second","spec":"s","touches":["u.txt"]}]}`)
	seedRun(t, s, "implement", 1)
	for _, pair := range [][2][]string{
		{{"status", "g-1"}, {"status", "G-1"}},
		{{"usage", "g-1"}, {"usage", "G-1"}},
		{{"log", "t-1"}, {"log", "G-1/T-1"}},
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
	goal, tasks, edges, err := graph.ParseNewGoalSpec([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.RegisterGoal(context.Background(), goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
}

func seqTaskAction(t *testing.T, action string) {
	var states []string
	for _, numbered := range []bool{true, false} {
		dir, s := projectStore(t)
		addSeqGoal(t, s, `{"title":"goal","spec":"s","tasks":[{"title":"task","spec":"s","touches":["t.txt"]},{"title":"second","spec":"s","touches":["u.txt"]}]}`)
		ref := graph.TaskRef{GoalID: "G-1", ID: "T-2"}
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
		id, err := s.StartRun(context.Background(), store.Run{GoalID: "G-1", TaskID: "T-2", Attempt: 1, Round: 1, Stage: "implement", StartedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.FinishRun(context.Background(), id, "failed", graph.GateFailed, `{}`, time.Date(2026, 1, 1, 0, 1, 0, 0, time.UTC)); err != nil {
			t.Fatal(err)
		}
		compareSQL(t, compareDB(t, dir), "UPDATE tasks SET status='blocked',blocked_reason=? WHERE goal_id=? AND id=?", string(graph.GateFailed), "G-1", "T-2")
		if action == "reopen" {
			transitionTask(t, s, ref, graph.Event{Kind: graph.Close, Reason: "replaced"})
		}
		label := "G-1/T-2"
		if numbered {
			label = "t-2"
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
