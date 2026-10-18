package engine

import (
	"encoding/json"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func newOtherGoalFixture(t *testing.T) *fixture {
	f := newGitFixture(t, nil, nil)
	for _, data := range []string{
		`{"id":"a","title":"A","spec":"First goal","tasks":[{"id":"t1","title":"First task","spec":"First task","touches":["a.txt"]}]}`,
		`{"id":"b","title":"B","spec":"Second goal","tasks":[{"id":"t1","title":"Second task","spec":"Second task","deps":["a/t1"],"touches":["b.txt"]}]}`,
	} {
		goal, tasks, edges, err := graph.ParseGoalSpec([]byte(data))
		if err != nil {
			t.Fatal(err)
		}
		goal.Issue = 9
		if err := f.db.AddGoal(f.ctx, goal, tasks, edges); err != nil {
			t.Fatal(err)
		}
	}
	_, edges, err := f.e.graph(f.ctx)
	if err != nil || len(edges) != 1 || edges[0] != (graph.Edge{GoalID: "b", FromGoal: "a", From: "t1", To: "t1"}) {
		t.Fatalf("graph edges=%+v err=%v", edges, err)
	}
	assertOtherGoalDefinitions(t, f)
	return f
}

func assertOtherGoalDefinitions(t *testing.T, f *fixture) {
	for _, id := range []string{"a", "b"} {
		goal, err := f.e.maestroGoal(f.ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		var definition struct {
			Tasks []goalTaskDefinition `json:"tasks"`
		}
		if err := json.Unmarshal([]byte(goal.JSON), &definition); err != nil {
			t.Fatal(err)
		}
		if len(definition.Tasks) != 1 {
			t.Fatal(definition)
		}
		deps := definition.Tasks[0].Deps
		if id == "a" && len(deps) != 0 || id == "b" && (len(deps) != 1 || deps[0] != "a/t1") {
			t.Fatalf("%s deps=%v", id, deps)
		}
		if _, err := f.db.UpdateGoal(f.ctx, []byte(goal.JSON), "maestro"); err != nil {
			t.Fatal(err)
		}
	}
}
