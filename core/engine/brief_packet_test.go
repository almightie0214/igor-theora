package engine

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestBriefPacketConversationWindow(t *testing.T) {
	f := newBriefFixture(t, oneTask())
	now := f.clock.Now()
	for i := 1; i <= 13; i++ {
		at := now.Add(-time.Duration(14-i) * time.Hour)
		if i == 1 {
			at = now.Add(-25 * time.Hour)
		}
		if _, err := f.db.AddBriefing(f.ctx, 42, int64(i), fmt.Sprintf("question-%02d ", i)+strings.Repeat("가", 1200), at); err != nil {
			t.Fatal(err)
		}
		row, err := f.db.PendingBriefing(f.ctx, at)
		if err != nil || row == nil {
			t.Fatal(row, err)
		}
		if err := f.db.AnswerBriefing(f.ctx, row.ID, 99, fmt.Sprintf("answer-%02d ", i)+strings.Repeat("나", 1200), at); err != nil {
			t.Fatal(err)
		}
	}
	packet, err := f.e.briefPacket(f.ctx, store.Briefing{ChatID: 42, Text: "current"})
	if err != nil {
		t.Fatal(err)
	}
	requireText(t, packet, "# Briefing\ncurrent", "# Snapshot", "g1/t1", "question-04", "answer-13", "# Finish")
	for _, absent := range []string{"question-01", "question-02", "question-03", strings.Repeat("가", 1000), strings.Repeat("나", 1000)} {
		if strings.Contains(packet, absent) {
			t.Fatal("unexpected history", absent)
		}
	}
}

func TestBriefTaskAndLogViews(t *testing.T) {
	f := newBriefFixture(t, oneTask())
	actions := briefActions{ctx: f.ctx, e: f.e, id: 1}
	for i := 1; i <= 2; i++ {
		id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Stage: "implement", Attempt: i, StartedAt: f.clock.Now()})
		if err != nil {
			t.Fatal(err)
		}
		if err := f.db.AppendEvent(f.ctx, id, "note", fmt.Sprintf(`{"text":"attempt-%d"}`, i), f.clock.Now()); err != nil {
			t.Fatal(err)
		}
	}
	text, err := actions.Task("g1/t1")
	if err != nil {
		t.Fatal(err)
	}
	var task struct {
		ID, Spec, UpdatedAt string
		Runs                []store.Run
	}
	if err := json.Unmarshal([]byte(text), &task); err != nil {
		t.Fatal(err)
	}
	if task.ID != "t1" || len(task.Runs) != 2 || task.Spec != "Implement t1" {
		t.Fatal(text)
	}
	text, err = actions.Log("g1/t1", 1)
	if err != nil || !strings.Contains(text, "attempt-2") || strings.Contains(text, "attempt-1") {
		t.Fatal(text, err)
	}
	if graph.GoalStatus([]graph.Task{f.task("t1")}) != "open" {
		t.Fatal("reads changed Task")
	}
}

func TestBriefReadRejectsUnknownTargets(t *testing.T) {
	f := newBriefFixture(t, oneTask())
	actions := briefActions{ctx: f.ctx, e: f.e, id: 1}
	if _, err := actions.Log("g1/absent", 30); err == nil {
		t.Fatal("unknown Task accepted")
	}
	if _, err := actions.Task(store.BriefGoal + "/" + store.BriefTask); err == nil {
		t.Fatal("reserved Task exposed")
	}
	if _, err := actions.Tell("g1/absent", "instruction"); err == nil {
		t.Fatal("unknown target accepted")
	}
	if _, err := actions.Task("invalid"); err == nil {
		t.Fatal("invalid ref accepted")
	}
	if graph.GoalStatus([]graph.Task{f.task("t1")}) != "open" {
		t.Fatal("reads changed Task")
	}
}
