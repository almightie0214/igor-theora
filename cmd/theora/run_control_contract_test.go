package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/graph"
	"os"
	"strings"
	"testing"
)

func caseExecutionCommandScopes(t *testing.T) {
	log := consoleExecutionEvidence(t)
	a, sa, b, sb, _, _, _ := consoleExecutionFixture(t)
	wake := readyConsoleExecution(t, a)
	readyConsoleExecution(t, b)
	goal, err := sa.Goal(context.Background(), "g")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args []string
		keys []string
	}{
		{[]string{"start", "other"}, []string{"other/a"}},
		{[]string{"start", "g/b"}, []string{"g/a", "g/b", "other/a"}},
		{[]string{"stop", "g/b"}, []string{"g/a", "other/a"}},
		{[]string{"stop", "g"}, []string{"other/a"}},
		{[]string{"start", "g"}, []string{"g/a", "g/b", "other/a"}},
		{[]string{"stop"}, nil},
		{[]string{"start"}, []string{"g/a", "g/b", "other/a"}},
		{[]string{"goal", "stop", "g"}, []string{"other/a"}},
		{[]string{"goal", "start", fmt.Sprintf("G-%d", goal.Seq)}, []string{"g/a", "g/b", "other/a"}},
		{[]string{"stop"}, nil},
		{[]string{"start", "g/a"}, []string{"g/a"}},
	} {
		code, out, stderr := invoke(t, a, tc.args...)
		log("CLI %q: exit=%d stdout=%q stderr=%q", tc.args, code, out, stderr)
		if code != 0 || stderr != "" || !strings.Contains(out, "명령 세대") {
			t.Fatal(code, out, stderr)
		}
		selectedConsoleExecution(t, sa, tc.keys...)
		selectedConsoleExecution(t, sb)
		awaitSignal(t, wake)
	}
	before, err := sa.ExecutionControl(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"start", "g", "extra"}, {"stop", "g", "extra"}, {"start", "g/"}, {"stop", "g/a/x"}, {"stop", "G"}, {"stop", ""}, {"start", "missing"}, {"stop", "g/missing"}, {"start", "g/done"}, {"stop", "closed"}, {"start", "theora-compare-test"}} {
		code, out, stderr := invoke(t, a, args...)
		log("rejected CLI %q: exit=%d stdout=%q stderr=%q", args, code, out, stderr)
		if code == 0 || out != "" || stderr == "" {
			t.Fatal(args, code, out, stderr)
		}
		selectedConsoleExecution(t, sa, "g/a")
	}
	after, err := sa.ExecutionControl(context.Background())
	if err != nil || before != after {
		t.Fatal(before, after, err)
	}
}

func caseExecutionComparisonCommands(t *testing.T) {
	a, sa, _, _, _, _, _ := consoleExecutionFixture(t)
	ctx := context.Background()
	for _, action := range []string{"start", "start", "stop", "stop"} {
		code, out, stderr := invoke(t, a, "goal", action, "theora-compare-test")
		if code != 0 || stderr != "" || !strings.Contains(out, "theora-compare-test") {
			t.Fatal(code, out, stderr)
		}
		state, err := sa.TaskExecution(ctx, graph.TaskRef{GoalID: "theora-compare-test", ID: "arm"})
		if err != nil || state.Selected != (action == "start") {
			t.Fatal(state, err)
		}
	}
	selectedConsoleExecution(t, sa)
}

func caseExecutionRemovedCommands(t *testing.T) {
	log := consoleExecutionEvidence(t)
	a, sa, _, sb, _, _, _ := consoleExecutionFixture(t)
	readyConsoleExecution(t, a)
	before, err := sa.ExecutionControl(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"run", "--until", "g"}, {"run", "--until=g/a"}, {"stop", "--now"}, {"stop", "g/a", "--now=false"}} {
		code, out, stderr := invoke(t, a, args...)
		log("removed CLI %q: exit=%d stdout=%q stderr=%q", args, code, out, stderr)
		if code != 2 || out != "" || !strings.Contains(stderr, "제거") {
			t.Fatal(args, code, out, stderr)
		}
	}
	b := newTelegram(context.Background(), a, "", "http://unused.invalid", newConsoleSignals())
	text := b.control(context.Background(), sa, "/halt")
	log("Telegram /halt: %s", text)
	if !strings.Contains(text, "제거") {
		t.Fatal(text)
	}
	after, err := sa.ExecutionControl(context.Background())
	if err != nil || before != after {
		t.Fatal(before, after, err)
	}
	selectedConsoleExecution(t, sa)
	selectedConsoleExecution(t, sb)
	if _, err := os.Stat(runtimePath(a, "halt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("removed command wrote halt", err)
	}
}
