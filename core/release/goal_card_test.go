package release

import (
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestGoalCardChecklist(t *testing.T) {
	goal := graph.Goal{ID: "g", Title: "Goal", Summary: "summary", Spec: "spec", Design: "design"}
	tasks := []graph.Task{
		{ID: "done", Title: "Done", Status: graph.Done},
		{ID: "merged", Title: "Merged", Status: graph.Running},
		{ID: "pending", Title: "Pending", Status: graph.Pending},
	}
	card := goalCard(goal, tasks, "merged")
	for _, text := range []string{"- [x] done: Done", "- [x] merged: Merged", "- [ ] pending: Pending", "## Summary\n\nsummary", "## Specification\n\nspec", "## Tasks", "## Design\n\ndesign"} {
		if !strings.Contains(card, text) {
			t.Fatal("missing", text, card)
		}
	}
	if !strings.Contains(goalCard(goal, tasks), "- [ ] merged: Merged") {
		t.Fatal("marked unfinished Task done")
	}
}
