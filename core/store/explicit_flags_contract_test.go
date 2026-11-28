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
	if err != nil || tkErr != nil || g.ID != "first" || tk.ID != "work" {
		t.Fatalf("first seq: goal=%+v (%v) task=%+v (%v)", g, err, tk, tkErr)
	}
}

func checkCustomGoalReviewIDLifecycle(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	tasks := []graph.Task{
		{GoalID: "g", ID: "t1", Title: "T1", Spec: "s", Status: graph.ReadyStatus, Touches: []string{"core/a.go"}, Allowed: []string{"core/"}},
		{GoalID: "g", ID: "t2", Title: "T2", Spec: "s", Status: graph.Pending, Touches: []string{"core/b.go"}, Allowed: []string{"core/"}},
		{GoalID: "g", ID: "final-check", Title: "Goal 최종 검토", Spec: "review", Status: graph.Pending, Touches: []string{"core/"}, Allowed: []string{"core/"}, GoalReview: true},
	}
	edges := []graph.Edge{
		{GoalID: "g", From: "t1", To: "t2"},
		{GoalID: "g", From: "t1", To: "final-check"},
		{GoalID: "g", From: "t2", To: "final-check"},
	}
	designError(t, s.AddGoal(ctx, graph.Goal{ID: "g", Title: "G", Spec: "s"}, tasks, edges), nil)
	stored, err := s.Tasks(ctx, "g")
	designError(t, err, nil)
	review, err := s.Task(ctx, graph.TaskRef{GoalID: "g", ID: "final-check"})
	if err != nil || len(stored) != 3 || !review.GoalReview {
		t.Fatalf("stored review task: count=%d review=%+v err=%v", len(stored), review, err)
	}
	checkCustomGoalReviewExtend(t, s)
	checkCustomGoalReviewRuns(t, s)
}

func checkCustomGoalReviewExtend(t *testing.T, s *Store) {
	ctx := context.Background()
	_, err := s.UpdateGoal(ctx, []byte(`{"id":"g","add":[{"id":"t3","title":"T3","spec":"s","touches":["core/c.go"],"allowed":["core/"]}]}`), "human")
	designError(t, err, nil)
	afterEdges, err := s.Edges(ctx, "g")
	designError(t, err, nil)
	linked := false
	for _, e := range afterEdges {
		if e.From == "t3" && e.To == "final-check" {
			linked = true
		}
		if e.To == "goal-review" {
			t.Fatalf("extendGoalReview created hardcoded goal-review edge: %+v", e)
		}
	}
	if !linked {
		t.Fatalf("extendGoalReview did not link t3 to final-check: %+v", afterEdges)
	}
}

func checkCustomGoalReviewRuns(t *testing.T, s *Store) {
	ctx := context.Background()
	at := time.Date(2026, 11, 28, 1, 0, 0, 0, time.UTC)
	_, err := s.db.Exec(`UPDATE tasks SET status='done',merged_commit='m' WHERE goal_id='g' AND id<>'final-check'; UPDATE tasks SET status='ready' WHERE goal_id='g' AND id='final-check'`)
	designError(t, err, nil)
	ctrl, err := s.ExecutionControl(ctx)
	designError(t, err, nil)
	_, err = s.SelectExecution(ctx, ExecutionRequest{Scope: "task", Action: "start", Target: "g/final-check", ExpectedGeneration: ctrl.Generation})
	designError(t, err, nil)
	if _, _, err := s.StartGoalReviewRun(ctx, "g", "t1", DesignHash(""), at); err == nil {
		t.Fatal("StartGoalReviewRun accepted ordinary task")
	}
	if err := s.SetGoalReviewTouches(ctx, "g", "t1", []string{"core/a.go"}); err == nil {
		t.Fatal("SetGoalReviewTouches accepted ordinary task")
	}
	runID, _, err := s.StartGoalReviewRun(ctx, "g", "final-check", DesignHash(""), at)
	if err != nil || runID == 0 {
		t.Fatalf("StartGoalReviewRun rejected custom-ID review task: id=%d err=%v", runID, err)
	}
	designError(t, s.SetGoalReviewTouches(ctx, "g", "final-check", []string{"core/c.go"}), nil)
	got, err := s.ReviewTasks(ctx, []graph.TaskRef{{GoalID: "g", ID: "t1"}, {GoalID: "g", ID: "final-check"}})
	if err != nil || !got["g/final-check"] || got["g/t1"] {
		t.Fatalf("ReviewTasks mismatch: %+v %v", got, err)
	}
}

func checkDuplicateGoalReviewRejectedByDB(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	tasks := []graph.Task{
		{GoalID: "g", ID: "rev1", Title: "R1", Spec: "s", Status: graph.Pending, Touches: []string{"core/"}, GoalReview: true},
		{GoalID: "g", ID: "rev2", Title: "R2", Spec: "s", Status: graph.Pending, Touches: []string{"core/"}, GoalReview: true},
	}
	err := s.AddGoal(ctx, graph.Goal{ID: "g", Title: "G", Spec: "s"}, tasks, nil)
	if err == nil || !strings.Contains(err.Error(), "UNIQUE") {
		t.Fatalf("expected UNIQUE constraint error for duplicate goal_review=1, got %v", err)
	}
	// A different Goal may still have its own goal_review=1 task.
	for _, gid := range []string{"g1", "g2"} {
		err := s.AddGoal(ctx, graph.Goal{ID: gid, Title: gid, Spec: "s"}, []graph.Task{
			{GoalID: gid, ID: "rev", Title: "R", Spec: "s", Status: graph.Pending, Touches: []string{"core/"}, GoalReview: true},
		}, nil)
		if err != nil {
			t.Fatalf("goal %s review failed: %v", gid, err)
		}
	}
}

func checkCompareFlagControlsSelection(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	// Compare Goal without "theora-compare-" prefix must behave as compare.
	cmpTask := graph.Task{GoalID: "cmp-ab", ID: "arm-a", Title: "A", Spec: "s", Status: graph.ReadyStatus, Compare: `{"pair":1}`}
	if err := s.AddGoal(ctx, graph.Goal{ID: "cmp-ab", Title: "Compare", Spec: "s", Compare: true}, []graph.Task{cmpTask}, nil); err != nil {
		t.Fatal(err)
	}
	cmpGoal, err := s.Goal(ctx, "cmp-ab")
	if err != nil || !cmpGoal.Compare || !cmpGoal.Stopped {
		t.Fatalf("compare goal initial state: %+v %v", cmpGoal, err)
	}
	if changed, err := s.SetGoalStopped(ctx, "cmp-ab", false); err != nil || !changed {
		t.Fatalf("SetGoalStopped(cmp-ab, false): changed=%v err=%v", changed, err)
	}
	state, err := s.TaskExecution(ctx, graph.TaskRef{GoalID: "cmp-ab", ID: "arm-a"})
	if err != nil || !state.Selected {
		t.Fatalf("compare arm not selected after SetGoalStopped(false): %+v %v", state, err)
	}
	if _, err := s.SelectExecution(ctx, ExecutionRequest{Scope: "goal", Action: "start", Target: "cmp-ab", ExpectedGeneration: 1}); !errors.Is(err, graph.ErrExecutionTargetUnknown) {
		t.Fatalf("compare goal accepted by ordinary execution selection: %v", err)
	}
	// Ordinary Goal with "theora-compare-" prefix (Compare: false) must remain an ordinary Goal.
	ordTasks := []graph.Task{
		{GoalID: "theora-compare-ord", ID: "t1", Title: "T1", Spec: "s", Status: graph.ReadyStatus, Touches: []string{"a.go"}},
		{GoalID: "theora-compare-ord", ID: "t2", Title: "T2", Spec: "s", Status: graph.ReadyStatus, Touches: []string{"b.go"}},
	}
	if err := s.AddGoal(ctx, graph.Goal{ID: "theora-compare-ord", Title: "Ordinary", Spec: "s"}, ordTasks, nil); err != nil {
		t.Fatal(err)
	}
	storedOrd, err := s.Tasks(ctx, "theora-compare-ord")
	if err != nil || len(storedOrd) != 3 {
		t.Fatalf("ordinary theora-prefixed goal did not receive goal-review: %+v %v", storedOrd, err)
	}
	ctrl, err := s.ExecutionControl(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SelectExecution(ctx, ExecutionRequest{Scope: "goal", Action: "start", Target: "theora-compare-ord", ExpectedGeneration: ctrl.Generation}); err != nil {
		t.Fatalf("ordinary theora-prefixed goal rejected by execution selection: %v", err)
	}
}

func checkOrdinaryTaskNamedGoalReviewAvoidsCollision(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	// 1. Multi-task registration with an ordinary Task named "goal-review".
	multiSpec := `{"id":"multi","title":"Multi","spec":"s","tasks":[` +
		`{"id":"work","title":"Work","spec":"s","touches":["core/a.go"]},` +
		`{"id":"goal-review","title":"Ordinary named goal-review","spec":"s","touches":["core/b.go"]}]}`
	addGoalText(t, s, multiSpec)
	assertSingleAutoReview(t, s, "multi", "goal-review-2", []string{"work", "goal-review"})
	goal, tasks, edges, err := s.GoalCard(ctx, "multi")
	designError(t, err, nil)
	card, err := graph.FormatGoalCard(goal, tasks, edges)
	designError(t, err, nil)
	if _, _, _, err := graph.ParseGoalSpec([]byte(card)); err != nil {
		t.Fatalf("formatted card with colliding review ID failed ParseGoalSpec: %v\n%s", err, card)
	}

	// 2. Single-task Goal named "goal-review" extended via UpdateGoal add[].
	singleSpec := `{"id":"single","title":"Single","spec":"s","tasks":[{"id":"goal-review","title":"Ordinary single","spec":"s","touches":["core/a.go"]}]}`
	addGoalText(t, s, singleSpec)
	_, err = s.UpdateGoal(ctx, []byte(`{"id":"single","add":[{"id":"work","title":"Work","spec":"s","touches":["core/b.go"]}]}`), "human")
	designError(t, err, nil)
	assertSingleAutoReview(t, s, "single", "goal-review-2", []string{"goal-review", "work"})
	_, err = s.UpdateGoal(ctx, []byte(`{"id":"single","add":[{"id":"third","title":"Third","spec":"s","touches":["core/c.go"]}]}`), "human")
	designError(t, err, nil)
	assertSingleAutoReview(t, s, "single", "goal-review-2", []string{"goal-review", "work", "third"})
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
