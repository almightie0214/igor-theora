package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestConsoleRows(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, "console_rows_test.mjs")
	cmd.Dir = consoleModuleDir(t, "console_rows_test.mjs", "console_project_route_test.mjs")
	dom := strings.Replace(designStreamDOM, "globalThis.setInterval=fn=>{timers.set(++timerID,fn);return timerID;}", "globalThis.setInterval=(fn,ms)=>{timers.set(++timerID,{fn,ms});return timerID;}", 1)
	dom = strings.Replace(dom, "get id(){return this.attrs.id;}", "insertBefore(n,next){if(!next){this.append(n);return n;}n.remove();this.children.splice(this.children.indexOf(next),0,n);n.parent=this;return n;}get firstChild(){return this.children[0];}get id(){return this.attrs.id;}", 1)
	dom += "\nexport {root,timers};\n"
	if err := os.WriteFile(filepath.Join(cmd.Dir, "rows_dom.mjs"), []byte(dom), 0600); err != nil {
		t.Fatal(err)
	}
	output, err := cmd.CombinedOutput()
	t.Log(string(output))
	if err != nil {
		t.Fatal(err)
	}
}

func TestExecutionResponseWithoutSnapshot(t *testing.T) {
	_, _, b, _, id, _, h := consoleExecutionFixture(t)
	readyConsoleExecution(t, b)
	out := projectRequest(h, "POST", "/execution", "application/json", executionBody(id, "task", "start", "g/a", 0))
	var value consoleRow
	if err := json.Unmarshal(out.Body.Bytes(), &value); err != nil {
		t.Fatal(err)
	}
	if out.Code != 200 || value["snapshot"] != nil || value["generation"] == nil || value["control"] == nil {
		t.Fatal(out.Code, value)
	}
}

func TestConsoleRowsGoalTasks(t *testing.T) {
	project, s := projectStore(t)
	for _, id := range []string{"open", "ended", "closed"} {
		task := graph.Task{GoalID: id, ID: "a", Status: graph.ReadyStatus}
		if err := s.AddGoal(t.Context(), graph.Goal{ID: id}, []graph.Task{task}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.CloseGoal(t.Context(), "closed", "fixture", "human"); err != nil {
		t.Fatal(err)
	}
	ref := graph.TaskRef{GoalID: "ended", ID: "a"}
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "abcdef0"})
	signals := screenSignals(project)
	events := openScreen(t, signals, project, "")
	base := nextScreen(t, events)
	snapshot := base.data["sources"].([]any)[0].(map[string]any)["snapshot"].(map[string]any)
	if len(snapshot["tasks"].([]any)) != 1 || len(snapshot["goal_tasks"].([]any)) != 3 {
		t.Fatal(snapshot)
	}
	if snapshot["tasks"].([]any)[0].(map[string]any)["project"] != nil {
		t.Fatal("goal task source stamping changed the snapshot board row", snapshot)
	}
	for _, item := range snapshot["goal_tasks"].([]any) {
		if item.(map[string]any)["project"] != snapshot["project"].(map[string]any)["id"] {
			t.Fatal("goal task lost its source", item)
		}
	}
	transitionTask(t, s, graph.TaskRef{GoalID: "open", ID: "a"}, graph.Event{Kind: graph.AttemptStarted})
	signals.change(project, []string{"tasks"})
	rows := screenFind(t, screenBatch(t, events), "rows").data["goal_tasks"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["goal"] != "open" {
		t.Fatal(rows)
	}
}
