package engine

import (
	"encoding/json"
	"testing"
)

func updateDesign(t *testing.T, f *fixture, body string) {
	goal, err := f.db.Goal(f.ctx, "G-1")
	if err != nil {
		t.Fatal(err)
	}
	view, err := f.e.goalDefinition(f.ctx, goal.ID)
	if err != nil {
		t.Fatal(err)
	}
	var card map[string]any
	if err := json.Unmarshal([]byte(view.JSON), &card); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(map[string]any{"id": card["id"], "goal": map[string]any{"design": body}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.UpdateGoal(f.ctx, data, "human"); err != nil {
		t.Fatal(err)
	}
}
