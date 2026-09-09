package bridge

import (
	"context"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestLocalAPILaneMessagesReadOnlyAuthority(t *testing.T) {
	api, token, rt := localAPIFixture(t, false)
	harnessPublish(t, rt.root.flow)
	run := harnessClaim(t, rt.root.flow, "read-only-messages-claim")
	manifest := admitDetailFixture(t, rt, run)
	q := localRunQuery{Project: "project", Goal: "goal", Run: run.RunID, Agent: manifest.ID, Limit: 100}
	lane, err := runQueryLane(context.Background(), rt, q)
	if err != nil {
		t.Fatal(err)
	}
	// Preserve a real existing journal entry, not only an empty inbox.
	if _, err := rt.agents.store.SubmitLaneMessage(context.Background(), studio.LaneMessageCommand{Lane: lane, Run: q.Agent, Command: "existing", Kind: "note", Body: "preserved"}); err != nil {
		t.Fatal(err)
	}
	journal := func() []studio.Entry {
		t.Helper()
		entries, err := rt.agents.store.Query(context.Background(), studio.JournalQuery{Lane: lane, Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		return entries
	}
	beforeJournal := journal()
	before := localResult[localLaneMessages](t, api, token, "/api/run/messages/query", q)
	for _, command := range []string{"denied", "denied", "explicit-new"} {
		c := localLaneMessage{Project: q.Project, Goal: q.Goal, Run: q.Run, Agent: q.Agent, Command: command, Kind: "note", Body: "not admitted"}
		w := localRequest(t, api, token, "/api/run/messages/submit", c)
		if w.Code != 403 || w.Body.String() != "authority denied\n" {
			t.Fatalf("mutation authority: %d %q", w.Code, w.Body.String())
		}
	}
	after := localResult[localLaneMessages](t, api, token, "/api/run/messages/query", q)
	if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(beforeJournal, journal()) {
		t.Fatal("HTTP authority denial changed receipts or journal")
	}
}

func TestLocalAPILaneMessages(t *testing.T) {
	api, token, rt := localAPIFixture(t, true)
	harnessPublish(t, rt.root.flow)
	run := harnessClaim(t, rt.root.flow, "messages-claim")
	manifest := admitDetailFixture(t, rt, run)
	q := localLaneMessage{Project: "project", Goal: "goal", Run: run.RunID, Agent: manifest.ID, Command: "note-1", Kind: "note", Body: "test evidence"}
	first := localResult[studio.LaneMessageReceipt](t, api, token, "/api/run/messages/submit", q)
	if first.State != "waiting" {
		t.Fatal(first)
	}
	replay := localResult[studio.LaneMessageReceipt](t, api, token, "/api/run/messages/submit", q)
	if first != replay {
		t.Fatal(replay)
	}
	if w := localRequest(t, api, "wrong", "/api/run/messages/submit", q); w.Code != 401 {
		t.Fatal(w.Code)
	}
	q.Project = "foreign"
	if w := localRequest(t, api, token, "/api/run/messages/submit", q); w.Code != 403 {
		t.Fatal(w.Code)
	}
	q.Project = "project"
	q.Agent = "foreign"
	if w := localRequest(t, api, token, "/api/run/messages/submit", q); w.Code == 200 {
		t.Fatal("foreign Agent accepted")
	}
	q.Agent = manifest.ID
	harnessSettle(t, rt.root.flow, run)
	q.Command = "closed"
	closed := localResult[studio.LaneMessageReceipt](t, api, token, "/api/run/messages/submit", q)
	if closed.State != "rejected" || closed.Reason != "run_closed" {
		t.Fatal(closed)
	}
	page := localResult[localLaneMessages](t, api, token, "/api/run/messages/query", localRunQuery{Project: q.Project, Goal: q.Goal, Run: q.Run, Agent: q.Agent, Limit: 1})
	if page.Run != q.Agent || len(page.Entries) != 1 || !page.More {
		t.Fatal(page)
	}
}
