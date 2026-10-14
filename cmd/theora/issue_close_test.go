package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func completeIssueGoal(t *testing.T, s *store.Store) error {
	tasks, err := s.Tasks(context.Background(), "g")
	if err != nil {
		return err
	}
	for _, task := range tasks {
		r := graph.TaskRef{GoalID: "g", ID: task.ID}
		if task.Status == graph.Pending {
			transitionTask(t, s, r, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
		}
		transitionTask(t, s, r, graph.Event{Kind: graph.AttemptStarted})
		transitionTask(t, s, r, graph.Event{Kind: graph.AttemptMerged, Commit: "main-head"})
	}
	return nil
}

func TestStatusHasNoLandingSection(t *testing.T) {
	dir, s := projectStore(t)
	r := seedTask(t, s)
	transitionTask(t, s, r, graph.Event{Kind: graph.AttemptStarted})
	transitionTask(t, s, r, graph.Event{Kind: graph.AttemptMerged, Commit: "main-head"})
	seedRun(t, s, "land", 1)
	var out bytes.Buffer
	if err := statusOutputAll(context.Background(), s, nil, true, &out, dir); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "LANDING") || strings.Contains(out.String(), "landing") || !strings.Contains(out.String(), "done") {
		t.Fatal(out.String())
	}
	text, err := telegramStatus(context.Background(), s, dir, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(text, "LANDING") {
		t.Fatal(text)
	}
}

func TestSnapshotGoalWithoutLanding(t *testing.T) {
	dir, s := projectStore(t)
	r := seedTask(t, s)
	if err := s.SetGoalIssue(context.Background(), "g", 6); err != nil {
		t.Fatal(err)
	}
	transitionTask(t, s, r, graph.Event{Kind: graph.AttemptStarted})
	transitionTask(t, s, r, graph.Event{Kind: graph.AttemptMerged, Commit: "main-head"})
	seedRun(t, s, "land", 1)
	id := seedRun(t, s, "merge", 1)
	if err := s.AppendEvent(context.Background(), id, "note", `{"issue_close_failed":6}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	d, err := consoleSnapshot(context.Background(), s, dir)
	if err != nil {
		t.Fatal(err)
	}
	g := d.Goals[0]
	if g["status"] != "done" || g["issue"] != 6 || g["landing"] != nil || g["landed_commit"] != nil || g["pr"] != nil {
		t.Fatal(g)
	}
	if !strings.Contains(g["issue_close_failed"].(string), "issue #6을 닫지 못함") {
		t.Fatal(g)
	}
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"landing"`) || strings.Contains(string(raw), `"release"`) {
		t.Fatal(string(raw))
	}
	views := mustConsoleAsset(t, "views.js")
	if strings.Contains(views, "goalLandingCard") || !strings.Contains(views, "goalIssueCard") {
		t.Fatal("incorrect Goal card")
	}
}

func seedPastPublication(t *testing.T, s *store.Store) {
	for _, stage := range []string{"land", "release"} {
		id := seedRun(t, s, stage, 1)
		if err := s.FinishRun(context.Background(), id, "succeeded", "", `{"merged_commit":"main-head","issue_close_failed":9}`, store.Usage{}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTelegramNoLandingNotice(t *testing.T) {
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	seedTask(t, s)
	seedPastPublication(t, s)
	if err := b.notify(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	if len(api.sends) != 0 {
		t.Fatal(api.sends)
	}
	ctx := context.Background()
	id := seedRun(t, s, "merge", 1)
	if err := s.AppendEvent(ctx, id, "note", `{"issue_close_failed":9}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(ctx, graph.Goal{ID: "review-goal", Title: "Review"}, []graph.Task{{GoalID: "review-goal", ID: "goal-review", Title: "Review", Status: graph.ReadyStatus}}, nil); err != nil {
		t.Fatal(err)
	}
	id, _, err := s.StartGoalReviewRun(ctx, "review-goal", "goal-review", "", time.Now())
	if err != nil || id == 0 {
		t.Fatal(id, err)
	}
	if err := s.AppendEvent(ctx, id, "note", `{"issue_close_failed":9}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := b.notify(context.Background(), s); err != nil {
			t.Fatal(err)
		}
	}
	if len(api.sends) != 2 {
		t.Fatal(api.sends)
	}
	for _, send := range api.sends {
		text := send["text"].(string)
		if !strings.Contains(text, "issue #9을 닫지 못함") || strings.Contains(text, "착륙") {
			t.Fatal(text)
		}
	}
}
