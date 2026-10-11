package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/briefer"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestBriefPacketConversationWindow(t *testing.T) {
	t.Parallel()
	deps := newPacketDeps(t, oneTask())
	ctx := context.Background()
	now := deps.Clock.Now()
	for i := 1; i <= 13; i++ {
		at := now.Add(-time.Duration(14-i) * time.Hour)
		if i == 1 {
			at = now.Add(-25 * time.Hour)
		}
		if _, err := deps.Store.AddBriefing(ctx, 42, int64(i), fmt.Sprintf("question-%02d ", i)+strings.Repeat("가", 1200), at); err != nil {
			t.Fatal(err)
		}
		row, err := deps.Store.PendingBriefing(ctx, at)
		if err != nil || row == nil {
			t.Fatal(row, err)
		}
		if err := deps.Store.AnswerBriefing(ctx, row.ID, 99, fmt.Sprintf("answer-%02d ", i)+strings.Repeat("나", 1200), at); err != nil {
			t.Fatal(err)
		}
	}
	packet, err := New(deps).briefPacket(ctx, store.Briefing{ChatID: 42, Text: "current"})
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
	t.Parallel()
	f := newBriefFixture(t, oneTask())
	actions := briefer.Actions{Ctx: f.ctx, Store: f.db, ID: 1, Wake: f.e.Wake}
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

func TestBriefInboxDropsResolvedMaestro(t *testing.T) {
	t.Parallel()
	f := newFixture(t, []graph.Task{{ID: "old", Touches: []string{"old.txt"}}, {ID: "picked", Touches: []string{"picked.txt"}}, {ID: "held", Touches: []string{"held.txt"}}}, nil)
	inboxMarkDone(f, "old")
	inboxMaestro(f, "old", `{"action":"escalate","reason":"stale-escalate"}`)
	inboxMarkDone(f, "picked")
	inboxMaestro(f, "picked", `{"action":"answer","text":"stale-answer"}`)
	inboxBlockNeeds(f, "held", "which?")
	inboxFailRun(f, "held", "implement", graph.NeedsInput)
	inboxMaestro(f, "held", `{"action":"escalate","reason":"handover-reason"}`)
	packet, err := f.e.briefPacket(f.ctx, store.Briefing{Text: "now"})
	if err != nil {
		t.Fatal(err)
	}
	inbox := briefInboxText(packet)
	for _, absent := range []string{"g1/old escalate stale-escalate", "g1/picked answer stale-answer"} {
		if strings.Contains(inbox, absent) {
			t.Fatalf("done maestro line %q in %s", absent, inbox)
		}
	}
	if !strings.Contains(inbox, "g1/held escalate handover-reason limit=false") {
		t.Fatalf("missing handover line: %s", inbox)
	}
}

func inboxMarkDone(f *fixture, id string) {
	f.transition(id, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition(id, graph.Event{Kind: graph.AttemptStarted})
	f.transition(id, graph.Event{Kind: graph.AttemptMerged, Commit: "abc"})
}

func briefInboxText(packet string) string {
	const marker = "\nInbox\n"
	i := strings.Index(packet, marker)
	if i < 0 {
		return ""
	}
	rest := packet[i+len(marker):]
	if j := strings.Index(rest, "\nEngine:"); j >= 0 {
		return rest[:j]
	}
	return rest
}

func TestBriefReadRejectsUnknownTargets(t *testing.T) {
	t.Parallel()
	f := newBriefFixture(t, oneTask())
	actions := briefer.Actions{Ctx: f.ctx, Store: f.db, ID: 1, Wake: f.e.Wake}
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
