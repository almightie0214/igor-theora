package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestExplicitGoalAndReviewFlags(t *testing.T) {
	t.Run("ReservedNegativeSeedsAndFirstSeqOne", checkReservedNegativeSeedsAndFirstSeqOne)
	t.Run("CustomGoalReviewIDLifecycle", checkCustomGoalReviewIDLifecycle)
	t.Run("OrdinaryTaskNamedGoalReviewAvoidsCollision", checkOrdinaryTaskNamedGoalReviewAvoidsCollision)
	t.Run("DuplicateGoalReviewRejectedByDB", checkDuplicateGoalReviewRejectedByDB)
	t.Run("CompareFlagControlsSelection", checkCompareFlagControlsSelection)
}

func checkReservedNegativeSeedsAndFirstSeqOne(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	assertReservedSeq(t, s)
	designError(t, func() error {
		_, err := s.StartCheckRun(ctx, Run{StartedAt: time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)})
		return err
	}(), nil)
	designError(t, func() error {
		_, err := s.StartWikiRun(ctx, Run{StartedAt: time.Date(2026, 11, 28, 0, 1, 0, 0, time.UTC)})
		return err
	}(), nil)
	addGoalText(t, s, seqGoal("first", "work"))
	g, err := s.GoalBySeq(ctx, 1)
	tk, tkErr := s.TaskBySeq(ctx, 1)
	if err != nil || tkErr != nil || g.ID != "G-1" || tk.ID != "T-1" {
		t.Fatalf("first seq: goal=%+v (%v) task=%+v (%v)", g, err, tk, tkErr)
	}
}

func checkCustomGoalReviewIDLifecycle(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	tasks := []graph.Task{
		{ID: "1", Title: "T1", Spec: "s", Status: graph.ReadyStatus, Touches: []string{"core/a.go"}, Allowed: []string{"core/"}},
		{ID: "2", Title: "T2", Spec: "s", Status: graph.Pending, Touches: []string{"core/b.go"}, Allowed: []string{"core/"}},
		{ID: "3", Title: "Goal 최종 검토", Spec: "review", Status: graph.Pending, Touches: []string{"core/"}, Allowed: []string{"core/"}, GoalReview: true},
	}
	edges := []graph.Edge{
		{From: "1", To: "2"},
		{From: "1", To: "3"},
		{From: "2", To: "3"},
	}
	designError(t, s.AddGoal(ctx, graph.Goal{Title: "G", Spec: "s"}, tasks, edges), nil)
	stored, err := s.Tasks(ctx, "G-1")
	designError(t, err, nil)
	review, err := s.Task(ctx, graph.TaskRef{GoalID: "G-1", ID: "T-3"})
	if err != nil || len(stored) != 3 || !review.GoalReview {
		t.Fatalf("stored review task: count=%d review=%+v err=%v", len(stored), review, err)
	}
	checkCustomGoalReviewExtend(t, s)
	checkCustomGoalReviewRuns(t, s)
}

func checkCustomGoalReviewExtend(t *testing.T, s *Store) {
	ctx := context.Background()
	_, err := s.UpdateGoal(ctx, []byte(`{"id":"G-1","add":[{"title":"T3","spec":"s","touches":["core/c.go"],"allowed":["core/"]}]}`), "human")
	designError(t, err, nil)
	afterEdges, err := s.Edges(ctx, "G-1")
	designError(t, err, nil)
	linked := false
	for _, e := range afterEdges {
		if e.From == "T-4" && e.To == "T-3" {
			linked = true
		}
		if e.To == "goal-review" {
			t.Fatalf("extendGoalReview created hardcoded goal-review edge: %+v", e)
		}
	}
	if !linked {
		t.Fatalf("extendGoalReview did not link T-4 to T-3: %+v", afterEdges)
	}
}

func checkCustomGoalReviewRuns(t *testing.T, s *Store) {
	ctx := context.Background()
	at := time.Date(2026, 11, 28, 1, 0, 0, 0, time.UTC)
	_, err := s.db.Exec(`UPDATE tasks SET status='done',merged_commit='m' WHERE goal_id='G-1' AND id<>'T-3'; UPDATE tasks SET status='ready' WHERE goal_id='G-1' AND id='T-3'`)
	designError(t, err, nil)
	ctrl, err := s.ExecutionControl(ctx)
	designError(t, err, nil)
	_, err = s.SelectExecution(ctx, ExecutionRequest{Scope: "task", Action: "start", Target: "G-1/T-3", ExpectedGeneration: ctrl.Generation})
	designError(t, err, nil)
	if _, _, err := s.StartGoalReviewRun(ctx, "G-1", "T-1", DesignHash(""), at); err == nil {
		t.Fatal("StartGoalReviewRun accepted ordinary task")
	}
	if err := s.SetGoalReviewTouches(ctx, "G-1", "T-1", []string{"core/a.go"}); err == nil {
		t.Fatal("SetGoalReviewTouches accepted ordinary task")
	}
	runID, _, err := s.StartGoalReviewRun(ctx, "G-1", "T-3", DesignHash(""), at)
	if err != nil || runID == 0 {
		t.Fatalf("StartGoalReviewRun rejected review task: id=%d err=%v", runID, err)
	}
	designError(t, s.SetGoalReviewTouches(ctx, "G-1", "T-3", []string{"core/c.go"}), nil)
	got, err := s.ReviewTasks(ctx, []graph.TaskRef{{GoalID: "G-1", ID: "T-1"}, {GoalID: "G-1", ID: "T-3"}})
	if err != nil || !got["G-1/T-3"] || got["G-1/T-1"] {
		t.Fatalf("ReviewTasks mismatch: %+v %v", got, err)
	}
}

func checkDuplicateGoalReviewRejectedByDB(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	tasks := []graph.Task{
		{Title: "R1", Spec: "s", Status: graph.Pending, Touches: []string{"core/"}, GoalReview: true},
		{Title: "R2", Spec: "s", Status: graph.Pending, Touches: []string{"core/"}, GoalReview: true},
	}
	err := s.AddGoal(ctx, graph.Goal{Title: "G", Spec: "s"}, tasks, nil)
	if err == nil || !strings.Contains(err.Error(), "UNIQUE") {
		t.Fatalf("expected UNIQUE constraint error for duplicate goal_review=1, got %v", err)
	}
	// A different Goal may still have its own goal_review=1 task.
	for _, title := range []string{"g1", "g2"} {
		err := s.AddGoal(ctx, graph.Goal{Title: title, Spec: "s"}, []graph.Task{
			{Title: "R", Spec: "s", Status: graph.Pending, Touches: []string{"core/"}, GoalReview: true},
		}, nil)
		if err != nil {
			t.Fatalf("goal %s review failed: %v", title, err)
		}
	}
}

func checkCompareFlagControlsSelection(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	checkCompareFlagGoalSelection(t, s, ctx)
	checkOrdinaryGoalSelection(t, s, ctx)
}

func checkCompareFlagGoalSelection(t *testing.T, s *Store, ctx context.Context) {
	t.Helper()
	cmpTask := graph.Task{Title: "A", Spec: "s", Status: graph.ReadyStatus, Compare: `{"pair":1}`}
	cmpCreated, cmpAssigned, err := s.RegisterGoal(ctx, graph.Goal{Title: "Compare", Spec: "s", Compare: true}, []graph.Task{cmpTask}, nil)
	if err != nil {
		t.Fatal(err)
	}
	cmpGoal, err := s.Goal(ctx, cmpCreated.ID)
	if err != nil || !cmpGoal.Compare || !cmpGoal.Stopped {
		t.Fatalf("compare goal initial state: %+v %v", cmpGoal, err)
	}
	if changed, err := s.SetGoalStopped(ctx, cmpCreated.ID, false); err != nil || !changed {
		t.Fatalf("SetGoalStopped(%s, false): changed=%v err=%v", cmpCreated.ID, changed, err)
	}
	state, err := s.TaskExecution(ctx, graph.TaskRef{GoalID: cmpCreated.ID, ID: cmpAssigned[0].ID})
	if err != nil || !state.Selected {
		t.Fatalf("compare arm not selected after SetGoalStopped(false): %+v %v", state, err)
	}
	if _, err := s.SelectExecution(ctx, ExecutionRequest{Scope: "goal", Action: "start", Target: cmpCreated.ID, ExpectedGeneration: 1}); !errors.Is(err, graph.ErrExecutionTargetUnknown) {
		t.Fatalf("compare goal accepted by ordinary execution selection: %v", err)
	}
}

func checkOrdinaryGoalSelection(t *testing.T, s *Store, ctx context.Context) {
	t.Helper()
	ordTasks := []graph.Task{
		{Title: "T1", Spec: "s", Status: graph.ReadyStatus, Touches: []string{"a.go"}},
		{Title: "T2", Spec: "s", Status: graph.ReadyStatus, Touches: []string{"b.go"}},
	}
	ordCreated, _, err := s.RegisterGoal(ctx, graph.Goal{Title: "Ordinary", Spec: "s"}, ordTasks, nil)
	if err != nil {
		t.Fatal(err)
	}
	storedOrd, err := s.Tasks(ctx, ordCreated.ID)
	if err != nil || len(storedOrd) != 3 || !storedOrd[2].GoalReview {
		t.Fatalf("ordinary goal did not receive goal-review: %+v %v", storedOrd, err)
	}
	ctrl, err := s.ExecutionControl(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SelectExecution(ctx, ExecutionRequest{Scope: "goal", Action: "start", Target: ordCreated.ID, ExpectedGeneration: ctrl.Generation}); err != nil {
		t.Fatalf("ordinary goal rejected by execution selection: %v", err)
	}
}

func checkOrdinaryTaskNamedGoalReviewAvoidsCollision(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	// 1. Multi-task registration assigns numeric T-<m> including auto-added review task.
	multiSpec := `{"title":"Multi","spec":"s","tasks":[` +
		`{"title":"Work","spec":"s","touches":["core/a.go"]},` +
		`{"title":"Ordinary named goal-review","spec":"s","touches":["core/b.go"]}]}`
	addGoalText(t, s, multiSpec)
	assertSingleAutoReview(t, s, "G-1", "T-3", []string{"T-1", "T-2"})
	goal, tasks, edges, err := s.GoalCard(ctx, "G-1")
	designError(t, err, nil)
	card, err := graph.FormatGoalCard(goal, tasks, edges)
	designError(t, err, nil)
	if _, _, _, err := graph.ParseGoalSpec([]byte(card)); err != nil {
		t.Fatalf("formatted card failed ParseGoalSpec: %v\n%s", err, card)
	}

	// 2. Single-task Goal extended via UpdateGoal add[] gets numeric review task.
	singleSpec := `{"title":"Single","spec":"s","tasks":[{"title":"Ordinary single","spec":"s","touches":["core/a.go"]}]}`
	addGoalText(t, s, singleSpec)
	_, err = s.UpdateGoal(ctx, []byte(`{"id":"G-2","add":[{"title":"Work","spec":"s","touches":["core/b.go"]}]}`), "human")
	designError(t, err, nil)
	assertSingleAutoReview(t, s, "G-2", "T-6", []string{"T-4", "T-5"})
	_, err = s.UpdateGoal(ctx, []byte(`{"id":"G-2","add":[{"title":"Third","spec":"s","touches":["core/c.go"]}]}`), "human")
	designError(t, err, nil)
	assertSingleAutoReview(t, s, "G-2", "T-6", []string{"T-4", "T-5", "T-7"})
}

func assertSingleAutoReview(t *testing.T, s *Store, goalID, wantReviewID string, wantOrdinary []string) {
	t.Helper()
	ctx := context.Background()
	tasks, err := s.Tasks(ctx, goalID)
	designError(t, err, nil)
	var reviews []graph.Task
	ordinary := map[string]bool{}
	for _, task := range tasks {
		if task.GoalReview {
			reviews = append(reviews, task)
		} else {
			ordinary[task.ID] = true
		}
	}
	if len(reviews) != 1 || reviews[0].ID != wantReviewID || len(ordinary) != len(wantOrdinary) {
		t.Fatalf("goal %s tasks mismatch: reviews=%+v ordinary=%v", goalID, reviews, ordinary)
	}
	edges, err := s.Edges(ctx, goalID)
	designError(t, err, nil)
	linked := map[string]bool{}
	for _, edge := range edges {
		if edge.To == wantReviewID {
			linked[edge.From] = true
		}
	}
	for _, id := range wantOrdinary {
		if !ordinary[id] || !linked[id] {
			t.Fatalf("goal %s missing ordinary task or review edge for %s: ordinary=%v edges=%+v", goalID, id, ordinary, edges)
		}
	}
}
