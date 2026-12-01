package engine

import (
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func checkTaskContextResetAbsent(t *testing.T, state string) {
	f, chat, parent := newTaskContext(t)
	addTaskContextQuestion(t, f, chat, parent)
	if state == "answered" {
		designOK(t, f.db.Tell(f.ctx, graph.TaskRef{GoalID: "G-1", ID: "T-1"}, "human answer", "human"))
	} else {
		executionSQL(t, f, `UPDATE tasks SET attempt=2 WHERE goal_id='G-1' AND id='T-1'`)
	}
	designOK(t, f.db.ResetDesignChat(f.ctx, chat, f.clock.Now()))
	turn := queueDesign(t, f, chat, "continue with current context")
	req := runTaskContextActions(t, f, turn)
	if strings.Contains(requestText(req), taskContextBody) {
		t.Fatal("reset reintroduced an answered or discarded question", state)
	}
}
