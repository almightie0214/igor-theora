package bridge

import (
	"github.com/almightie0214/igor-theora/internal/studio"
	"testing"
)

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
