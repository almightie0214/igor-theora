package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func caseExecutionCommandScopes(t *testing.T) {
	testHome(t)
	log := consoleExecutionEvidence(t)
	a, sa, _, sb, _, _, _ := consoleExecutionFixture(t)
	wake := readyConsoleExecution(t, a)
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
		{[]string{"goal", "start", fmt.Sprintf("%s-%d", consoleProjectSources(a).Sources[0].Prefix, goal.Seq)}, []string{"g/a", "g/b", "other/a"}},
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
	testHome(t)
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
	testHome(t)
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
	b := newTelegram(context.Background(), a, "", "http://unused.invalid", newConsoleSignals(context.Background()))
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

func caseExecutionPriorityRequests(t *testing.T) {
	testHome(t)
	a, sa, b, sb, id, _, h := consoleExecutionFixture(t)
	beforeA := projectDBImage(t, a)
	ctx := context.Background()
	for i, goals := range [][]string{{"other", "g"}, {"g", "other"}, {}} {
		body := priorityBody(id, goals, int64(i))
		out := consoleProjectPost(h, "/execution/priority?project="+id, body)
		t.Logf("stopped parent priority %s -> HTTP %d %s", body, out.Code, out.Body.String())
		var reply struct {
			Project    string         `json:"project"`
			Accepted   bool           `json:"accepted"`
			Generation int64          `json:"generation"`
			Control    map[string]any `json:"control"`
		}
		if err := json.Unmarshal(out.Body.Bytes(), &reply); err != nil || out.Code != 200 || !reply.Accepted || reply.Project != id || reply.Generation != int64(i+1) || reply.Control["generation"] != float64(i+1) {
			t.Fatal(reply, out.Code, out.Body, err)
		}
		rows, _, _, err := consoleTasks(ctx, sb)
		if err != nil {
			t.Fatal(err)
		}
		checkPriorityRows(t, rows, goals)
		if projectDBImage(t, a) != beforeA {
			t.Fatal("priority changed home project")
		}
		selectedConsoleExecution(t, sa)
		selectedConsoleExecution(t, sb)
	}
	wake := readyConsoleExecution(t, b)
	out := consoleProjectPost(h, "/execution/priority", priorityBody(id, []string{"other"}, 3))
	if out.Code != 200 {
		t.Fatal(out.Code, out.Body)
	}
	awaitSignal(t, wake)
	checkPriorityRejections(t, h, a, b, id)
	currentID := consoleProjectSources(a).Sources[0].ID
	out = consoleProjectPost(h, "/execution/priority?project="+currentID, priorityBody(currentID, []string{"g"}, 0))
	if out.Code != 200 {
		t.Fatal(out.Code, out.Body)
	}
	goal, err := sa.Goal(ctx, "g")
	if err != nil || goal.Priority != 1 {
		t.Fatal(goal, err)
	}
	setEndpointContract(t, b, 0)
	assertExecutionRejected(t, h, a, b, "/execution/priority", priorityBody(id, []string{}, 4), 503, t.Logf)
}

func checkPriorityRows(t *testing.T, rows []consoleRow, goals []string) {
	want := map[string]int{}
	for position, goal := range goals {
		want[goal] = position + 1
	}
	for _, row := range rows {
		if row["priority"] != want[row["id"].(string)] {
			t.Fatal("snapshot priority", row, want)
		}
	}
}

func priorityBody(id string, goals []string, generation int64) string {
	data, _ := json.Marshal(map[string]any{"project": id, "goals": goals, "expected_generation": generation})
	return string(data)
}

func checkPriorityRejections(t *testing.T, h http.Handler, a, b, id string) {
	valid := priorityBody(id, []string{"g"}, 4)
	for _, body := range []string{
		`{}`, priorityBody("unknown", []string{"g"}, 4), priorityBody(b, []string{"g"}, 4),
		priorityBody(id, []string{"g", "g"}, 4), priorityBody(id, []string{""}, 4),
		priorityBody(id, []string{"missing"}, 4), priorityBody(id, []string{"theora-compare-test"}, 4),
		strings.Replace(valid, `"goals":["g"]`, `"goals":null`, 1),
		strings.Replace(valid, `"goals":["g"]`, `"goals":{}`, 1),
		strings.Replace(valid, `"project"`, `"Project"`, 1),
		strings.Replace(valid, `"expected_generation":4`, `"expected_generation":null`, 1),
		strings.Replace(valid, `"expected_generation":4`, `"expected_generation":-1`, 1),
		strings.Replace(valid, `"expected_generation":4`, `"expected_generation":1.5`, 1),
		strings.TrimSuffix(valid, "}") + `,"expected_generation":4}`,
		strings.TrimSuffix(valid, "}") + `,"scope":"project"}`, valid + ` {}`,
	} {
		assertExecutionRejected(t, h, a, b, "/execution/priority", body, 400, t.Logf)
	}
	assertExecutionRejected(t, h, a, b, "/execution/priority", priorityBody(id, []string{"closed"}, 4), 409, t.Logf)
	assertExecutionRejected(t, h, a, b, "/execution/priority", priorityBody(id, []string{"g"}, 0), 409, t.Logf)
	for _, query := range []string{"project=", "project=unknown", "project=" + id + "&project=" + id, "bad=x", "bad=%zz", "project=" + id + ";x=1"} {
		assertExecutionRejected(t, h, a, b, "/execution/priority?"+query, valid, 400, t.Logf)
	}
	checkPriorityHTTP(t, h, a, b, valid)
}

func checkPriorityHTTP(t *testing.T, h http.Handler, a, b, body string) {
	for _, tc := range []struct {
		method, host, key, value string
		code                     int
	}{
		{"POST", "evil:1234", "", "", 403},
		{"POST", "localhost:1234", "Origin", "http://evil:1234", 403},
		{"POST", "localhost:1234", "Sec-Fetch-Site", "cross-site", 403},
		{"POST", "localhost:1234", "Content-Type", "text/plain", 400},
		{"GET", "localhost:1234", "", "", 405},
	} {
		beforeA, beforeB := projectDBImage(t, a), projectDBImage(t, b)
		r := httptest.NewRequest(tc.method, "http://"+tc.host+"/execution/priority", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if tc.key != "" {
			r.Header.Set(tc.key, tc.value)
		}
		out := httptest.NewRecorder()
		h.ServeHTTP(out, r)
		if out.Code != tc.code || projectDBImage(t, a) != beforeA || projectDBImage(t, b) != beforeB {
			t.Fatal(tc, out.Code, out.Body)
		}
	}
	assertExecutionRejected(t, h, a, b, "/execution/priority", `{"padding":"`+strings.Repeat("x", 64*1024)+`"}`, 400, t.Logf)
}
