package engine

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestDesignReadTools(t *testing.T) {
	t.Run("live cards and project list", fixtureBubble(func(t *testing.T) {
		f, chat := newDesignChatFixture(t, oneTask()...)
		goal, tasks, edges, err := f.db.GoalCard(f.ctx, "G-1")
		designOK(t, err)
		expected, err := graph.FormatGoalCard(goal, tasks, edges)
		designOK(t, err)
		f.e.deps.ProjectList = func(context.Context) (string, error) { return "target /checkout/target", nil }
		turn := queueDesignChat(t, f, chat, "inspect the existing Goal and projects")
		outputs := map[string]string{}
		f.provider.set("/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
			if n == 0 {
				card := toolCall("goal_show", map[string]any{"goal": "G-1"})
				design := toolCall("goal_show", map[string]any{"goal": "G-1", "design": true})
				card.CallID, design.CallID = "card", "design"
				return response(card, design, toolCall("project_list", map[string]any{})), nil
			}
			for _, item := range req.Items {
				if item.Kind == "function_call_output" {
					outputs[item.CallID] = item.Output
				}
			}
			return designAnswer(req, "inspected"), nil
		})
		runDesignChatInput(t, f, turn)
		var foundCard, foundDesign, foundProjects bool
		for _, out := range outputs {
			foundCard = foundCard || out == expected
			foundDesign = foundDesign || out == goal.Design
			foundProjects = foundProjects || strings.Contains(out, "target /checkout/target")
		}
		if !foundCard || !foundDesign || !foundProjects {
			t.Fatal("read tool output missing", outputs)
		}
		after, afterTasks, afterEdges, err := f.db.GoalCard(f.ctx, "G-1")
		designOK(t, err)
		beforeJSON, _ := json.Marshal([]any{goal, tasks, edges})
		afterJSON, _ := json.Marshal([]any{after, afterTasks, afterEdges})
		if string(beforeJSON) != string(afterJSON) {
			t.Fatal("inspection changed Goal state")
		}
	}))
}
