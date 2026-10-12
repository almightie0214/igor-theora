package engine

import (
	"encoding/json"
	"testing"
)

func updateDesign(t *testing.T, f *fixture, body string) {
	goal, err := f.db.Goal(f.ctx, "g1")
	if err != nil {
		t.Fatal(err)
	}
	task := f.task("t1")
	data, err := json.Marshal(map[string]any{"id": goal.ID, "title": goal.Title, "spec": goal.Spec, "design": body,
		"tasks": []any{map[string]any{"id": task.ID, "title": task.Title, "spec": task.Spec, "touches": task.Touches}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.UpdateGoal(f.ctx, data, "human"); err != nil {
		t.Fatal(err)
	}
}
