package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func seedRelatedTargets(t *testing.T, s *Store) {
	addGoalText(t, s, seqGoal("done", "a"))
	addGoalText(t, s, seqGoal("closed", "a"))
	addGoalText(t, s, seqGoal("open", "a"))
	generation := executionCommand(t, s, 0, "goal", "start", "G-3")
	_, err := s.SetGoalPriority(context.Background(), []string{"G-3"}, generation)
	designError(t, err, nil)
	designError(t, completeGoal(t, s, "G-1"), nil)
	_, err = s.CloseGoal(context.Background(), "G-2", "reference only", "human")
	designError(t, err, nil)
}

func relatedCard(title, field string) string {
	return strings.Replace(seqGoal(title, "a"), `"spec":"s"`, `"spec":"s"`+field, 1)
}

func assertRelatedGoals(t *testing.T, s *Store, id string, want []string) {
	ctx := context.Background()
	goal, err := s.Goal(ctx, id)
	designError(t, err, nil)
	bySeq, err := s.GoalBySeq(ctx, goal.Seq)
	designError(t, err, nil)
	card, _, _, err := s.GoalCard(ctx, id)
	designError(t, err, nil)
	goals, err := s.Goals(ctx)
	designError(t, err, nil)
	listed := goal
	listed.Spec, listed.Design = "", ""
	if !slices.Equal(goal.RelatedGoals, want) || goal.RelatedGoals == nil || !reflect.DeepEqual(bySeq, goal) || !reflect.DeepEqual(card, goal) || !slices.ContainsFunc(goals, func(g graph.Goal) bool { return reflect.DeepEqual(g, listed) }) {
		t.Fatalf("related Goal %s = %+v; want %v", id, goal, want)
	}
}

// Retain all Goal/Task definitions and execution values except the edited Goal's related list.
func relatedWorkState(t *testing.T, s *Store, owner string) string {
	ctx := context.Background()
	goals, err := s.Goals(ctx)
	designError(t, err, nil)
	var state []any
	for _, row := range goals {
		g, err := s.Goal(ctx, row.ID)
		designError(t, err, nil)
		if g.ID == owner {
			g.RelatedGoals = nil
		}
		state = append(state, g)
		tasks, err := s.Tasks(ctx, g.ID)
		designError(t, err, nil)
		edges, err := s.Edges(ctx, g.ID)
		designError(t, err, nil)
		state = append(state, tasks, edges)
	}
	state = append(state, seqRows(t, s, `SELECT printf('%s:%d:%d',goal_id||'/'||id,execution_selected,command_generation) FROM tasks ORDER BY goal_id,id`))
	state = append(state, seqRows(t, s, `SELECT printf('%s:%d',id,first_request_order) FROM goals ORDER BY id`))
	control, err := s.ExecutionControl(ctx)
	designError(t, err, nil)
	state = append(state, control)
	data, err := json.Marshal(state)
	designError(t, err, nil)
	return string(data)
}

func checkRelatedRegistration(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	seedRelatedTargets(t, s)
	before := relatedWorkState(t, s, "G-4")
	checkRelatedInvalidTargets(t, s, before)
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(relatedCard("new", `,"related_goals":["G-2","G-1"]`)))
	designError(t, err, nil)
	tasks[0].GoalID = "wrong-owner"
	if err := s.AddGoal(ctx, goal, tasks, edges); err == nil || relatedWorkState(t, s, "G-4") != before {
		t.Fatalf("failed Task write left context or Goal: %v", err)
	}
	addGoalText(t, s, relatedCard("new", `,"related_goals":["G-2","G-1"]`))
	assertRelatedGoals(t, s, "G-4", []string{"G-2", "G-1"})
	goal, tasks, edges, err = s.GoalCard(ctx, "G-4")
	designError(t, err, nil)
	if len(tasks) != 1 || tasks[0].Status != graph.ReadyStatus || len(edges) != 0 || goal.Priority != 0 || goal.Stopped {
		t.Fatalf("context became execution: %+v %+v %+v", goal, tasks, edges)
	}
	// Compare the pre-existing targets after removing only the new Goal from this fixture.
	_, err = s.db.Exec(`DELETE FROM tasks WHERE goal_id='G-4'; DELETE FROM goals WHERE id='G-4'`)
	designError(t, err, nil)
	if relatedWorkState(t, s, "G-4") != before {
		t.Fatal("registration changed related Goals or execution")
	}
}

func checkRelatedInvalidTargets(t *testing.T, s *Store, before string) {
	t.Helper()
	ctx := context.Background()
	for _, target := range []string{"G-99", DesignGoal} {
		goal, tasks, edges, err := graph.ParseGoalSpec([]byte(relatedCard("new", "")))
		designError(t, err, nil)
		goal.RelatedGoals = []string{"G-1", target}
		err = s.AddGoal(ctx, goal, tasks, edges)
		if err == nil || relatedWorkState(t, s, "G-4") != before {
			t.Fatalf("registration %s: %v or partial writes", target, err)
		}
		if target == "G-99" {
			var se *graph.SpecError
			if !errors.As(err, &se) || se.Rule != "related_goals_unknown" || se.Path != "$.related_goals[1]" {
				t.Fatalf("registration %s: %v", target, err)
			}
		}
	}
}

func checkRelatedUpdate(t *testing.T) {
	s, path := newExecutionStore(t)
	ctx := context.Background()
	seedRelatedTargets(t, s)
	seedUpdateGoal(t, s)
	control, err := s.ExecutionControl(ctx)
	designError(t, err, nil)
	generation := executionCommand(t, s, control.Generation, "goal", "start", "G-4")
	_, err = s.SetGoalPriority(ctx, []string{"G-4", "G-3"}, generation)
	designError(t, err, nil)
	run := actionRun(t, s, graph.TaskRef{GoalID: "G-4", ID: "T-4"}, "implement", "")
	before := relatedWorkState(t, s, "G-4")
	for _, row := range []struct {
		name, fields string
		want         []string
		count        int
	}{
		{"set", `"related_goals":["G-2","G-1","G-3"]`, []string{"G-2", "G-1", "G-3"}, 1},
		{"omit", `"title":"goal"`, []string{"G-2", "G-1", "G-3"}, 0},
		{"clear", `"related_goals":[]`, []string{}, 1},
		{"no change", `"related_goals":[]`, []string{}, 0},
	} {
		t.Run(row.name, func(t *testing.T) {
			count, err := s.UpdateGoal(ctx, []byte(`{"id":"G-4","goal":{`+row.fields+`}}`), "human")
			if err != nil || count != row.count {
				t.Fatalf("update: %d %v; want %d", count, err, row.count)
			}
			assertRelatedGoals(t, s, "G-4", row.want)
			if relatedWorkState(t, s, "G-4") != before {
				t.Fatal("context update changed definitions, deps, selection, priority or completion")
			}
		})
	}
	checkRelatedNote(t, s, run)
	for _, target := range []string{"G-99", DesignGoal} {
		snapshot := goalUpdateSnapshot(t, s)
		patch := fmt.Sprintf(`{"id":"G-4","goal":{"title":"changed","related_goals":["G-1",%q]},"update":[{"id":"T-5","drop_deps":["T-4"]}],"add":[{"title":"C","spec":"s","touches":["core/"]}]}`, target)
		count, err := s.UpdateGoal(ctx, []byte(patch), "human")
		var se *graph.SpecError
		if count != 0 || !errors.As(err, &se) || se.Path != "$.goal.related_goals[1]" || goalUpdateSnapshot(t, s) != snapshot {
			t.Fatalf("update refusal: %d %v or partial writes", count, err)
		}
		if target == "G-99" && se.Rule != "related_goals_unknown" {
			t.Fatalf("update refusal rule: %v", err)
		}
	}
	_, err = s.UpdateGoal(ctx, []byte(`{"id":"G-4","goal":{"related_goals":["G-1"]}}`), "human")
	designError(t, err, nil)
	// A writer that knows only the older fields must leave the new column intact.
	_, err = s.db.Exec(`UPDATE goals SET title='old writer',spec='old spec',summary='old summary',defect_of='',design='' WHERE id='G-4'`)
	designError(t, err, nil)
	_, err = s.UpdateGoal(ctx, []byte(`{"id":"G-4","goal":{"summary":"new summary"}}`), "human")
	designError(t, err, nil)
	designError(t, s.Close(), nil)
	s, err = Open(path)
	designError(t, err, nil)
	defer s.Close()
	assertRelatedGoals(t, s, "G-4", []string{"G-1"})
}

func checkRelatedNote(t *testing.T, s *Store, run int64) {
	events, err := s.Events(context.Background(), run)
	designError(t, err, nil)
	if len(events) != 2 {
		t.Fatalf("context notes: %+v", events)
	}
	var note struct {
		Action struct {
			Changed, Before map[string]map[string]json.RawMessage
		} `json:"operator_action"`
	}
	designError(t, json.Unmarshal([]byte(events[1].Payload), &note), nil)
	if string(note.Action.Before["goal"]["related_goals"]) != `["G-2","G-1","G-3"]` || string(note.Action.Changed["goal"]["related_goals"]) != `[]` {
		t.Fatalf("related change note: %s", events[1].Payload)
	}
}

func checkRelatedDrafts(t *testing.T) {
	s, path := newExecutionStore(t)
	ctx, at := context.Background(), designAt()
	seedRelatedTargets(t, s)
	chat := readyDraft(t, s)
	registeredCard := `{"id":"G-4","title":"Ready design","spec":"design spec","tasks":[{"id":"T-4","title":"Work","spec":"work spec","touches":["sample.go"],"allowed":["sample.go"]}]}`
	for i, row := range []struct {
		name, field string
		want        []string
	}{
		{"new", `,"related_goals":["G-1","G-2"]`, []string{"G-1", "G-2"}},
		{"same id omitted", "", []string{"G-1", "G-2"}},
		{"same id replaced", `,"related_goals":["G-2"]`, []string{"G-2"}},
		{"same id cleared", `,"related_goals":[]`, []string{}},
	} {
		t.Run(row.name, func(t *testing.T) {
			turn, err := s.AcceptDesignTurn(ctx, chat, DesignTurnInput{Text: row.name}, at)
			designError(t, err, nil)
			base := readyCard
			if i > 0 {
				base = registeredCard
			}
			card := strings.Replace(base, `"title":"Ready design"`, `"title":"Ready design"`+row.field, 1)
			_, revision, err := s.SaveDesignTurnDraft(ctx, chat, turn.ID, "D-1", []byte(card), at)
			designError(t, err, nil)
			designError(t, s.AnswerDesignTurn(ctx, turn.ID, 0, "saved", DesignTurnMeta{}, at), nil)
			draftPass(t, s, chat, revision, "pass", "done", "")
			_, _, err = s.RegisterReadyDesign(ctx, chat, "D-1", revision, at)
			designError(t, err, nil)
			designError(t, s.Close(), nil)
			s, err = Open(path)
			designError(t, err, nil)
			assertRelatedGoals(t, s, "G-4", row.want)
		})
	}
	defer s.Close()
	turn, err := s.AcceptDesignTurn(ctx, chat, DesignTurnInput{Text: "invalid context"}, at)
	designError(t, err, nil)
	card := strings.Replace(registeredCard, `"title":"Ready design"`, `"title":"Ready design","related_goals":["G-1","G-99"]`, 1)
	_, revision, err := s.SaveDesignTurnDraft(ctx, chat, turn.ID, "D-1", []byte(card), at)
	designError(t, err, nil)
	designError(t, s.AnswerDesignTurn(ctx, turn.ID, 0, "saved", DesignTurnMeta{}, at), nil)
	draftPass(t, s, chat, revision, "pass", "done", "")
	before := goalUpdateSnapshot(t, s)
	state := relatedWorkState(t, s, "G-4")
	drafts, err := s.DesignDrafts(ctx, chat)
	designError(t, err, nil)
	_, _, err = s.RegisterReadyDesign(ctx, chat, "D-1", revision, at)
	var invalid *graph.SpecError
	if !errors.As(err, &invalid) || invalid.Rule != "related_goals_unknown" || invalid.Path != "$.goal.related_goals[1]" {
		t.Fatalf("draft context registration: %v", err)
	}
	afterDrafts, err := s.DesignDrafts(ctx, chat)
	designError(t, err, nil)
	if before != goalUpdateSnapshot(t, s) || state != relatedWorkState(t, s, "G-4") || !reflect.DeepEqual(drafts, afterDrafts) {
		t.Fatal("refused draft changed Goal, Task, notes, selection or draft registration")
	}
}

func checkReadRelatedGoals(t *testing.T) {
	s, path := newExecutionStore(t)
	seedRelatedTargets(t, s)
	addGoalText(t, s, relatedCard("g", `,"related_goals":["G-2","G-1"]`))
	designError(t, s.Close(), nil)
	before := readDatabaseBytes(t, path)
	r, err := OpenReadOnly(path)
	designError(t, err, nil)
	assertRelatedGoals(t, r, "G-4", []string{"G-2", "G-1"})
	designError(t, r.Close(), nil)
	if !bytes.Equal(before, readDatabaseBytes(t, path)) {
		t.Fatal("context reads wrote database")
	}
	s, err = Open(path)
	designError(t, err, nil)
	defer s.Close()
	for _, raw := range []string{`null`, `"G-1"`, `["G-1","G-1"]`, `["G-4"]`, `not json`} {
		_, err = s.db.Exec(`UPDATE goals SET related_goals=? WHERE id='G-4'`, raw)
		designError(t, err, nil)
		r, err = OpenReadOnly(path)
		designError(t, err, nil)
		if _, err = r.Goal(context.Background(), "G-4"); err == nil {
			t.Fatalf("invalid stored context became empty: %s", raw)
		}
		designError(t, r.Close(), nil)
	}
}
