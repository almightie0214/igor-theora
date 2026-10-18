package main

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestDetailOverviewShowsSlug(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	seedTask(t, s)
	var snap struct{ Tasks []consoleRow }
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/snapshot")), &snap); err != nil {
		t.Fatal(err)
	}
	if len(snap.Tasks) != 1 || snap.Tasks[0]["goal"] != "g" || snap.Tasks[0]["id"] != "t" || snap.Tasks[0]["seq"] != float64(4) || snap.Tasks[0]["goal_seq"] != float64(4) {
		t.Fatalf("snapshot task identity: %+v", snap.Tasks)
	}
}

func TestConsoleDetailRelatedAndDone(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	addSeqGoal(t, s, `{"id":"g","title":"Goal","spec":"s","tasks":[{"id":"a","title":"First","spec":"s","touches":["a.txt"]},{"id":"b","title":"Second","spec":"s","touches":["b.txt"],"deps":["a"]}]}`)
	ref := graph.TaskRef{GoalID: "g", ID: "a"}
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "0123456789abcdef"})
	var detail struct {
		GoalSeq int          `json:"goal_seq"`
		Related []consoleRow `json:"related"`
	}
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/task/g/b")), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.GoalSeq != 4 || len(detail.Related) != 2 || detail.Related[0]["seq"] != float64(4) || detail.Related[0]["title"] != "First" || detail.Related[0]["status"] != "done" {
		t.Fatalf("completed predecessor: %+v", detail)
	}
	if _, err := s.CloseGoal(context.Background(), "g", "stop", "human"); err != nil {
		t.Fatal(err)
	}
	var done struct{ Rows []consoleRow }
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/done")), &done); err != nil {
		t.Fatal(err)
	}
	if len(done.Rows) != 1 || done.Rows[0]["goal_seq"] != float64(4) || done.Rows[0]["closed"] != true || done.Rows[0]["seq"] != float64(4) {
		t.Fatalf("closed goal done identity: %+v", done.Rows)
	}
}

func TestConsoleInboxLabelsCarrySeq(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	ref := seedTask(t, s)
	consoleNeedsInput(t, s, ref, "Which branch?", 1)
	finishConsoleMaestro(t, s, "t", `{"action":"escalate","reason":"Human choice"}`)
	var snapshot struct{ Inbox []consoleRow }
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/snapshot")), &snapshot); err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Inbox) != 2 {
		t.Fatal(snapshot.Inbox)
	}
	for _, notice := range snapshot.Inbox {
		title := notice["title"]
		if notice["task_title"] != nil {
			title = notice["task_title"]
		}
		if notice["seq"] != float64(4) || title != "task" || notice["goal"] != "g" || notice["task"] != "t" {
			t.Fatalf("inbox task label identity: %+v", notice)
		}
	}
	if err := s.Answer(context.Background(), ref, "use branch", "maestro"); err != nil {
		t.Fatal(err)
	}
	finishConsoleMaestro(t, s, "t", `{"action":"answer","text":"use branch"}`)
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/snapshot")), &snapshot); err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Inbox) != 1 || snapshot.Inbox[0]["kind"] != "decision" || snapshot.Inbox[0]["seq"] != float64(4) || snapshot.Inbox[0]["task_title"] != "task" {
		t.Fatalf("decision task label identity: %+v", snapshot.Inbox)
	}
}
