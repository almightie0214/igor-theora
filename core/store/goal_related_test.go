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
	generation := executionCommand(t, s, 0, "goal", "start", "open")
	_, err := s.SetGoalPriority(context.Background(), []string{"open"}, generation)
	designError(t, err, nil)
	designError(t, completeGoal(t, s, "done"), nil)
	_, err = s.CloseGoal(context.Background(), "closed", "reference only", "human")
	designError(t, err, nil)
}

func relatedCard(id, field string) string {
	return strings.Replace(seqGoal(id, "a"), `"title":"short"`, `"title":"short"`+field, 1)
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
	if !slices.Equal(goal.RelatedGoals, want) || goal.RelatedGoals == nil || !reflect.DeepEqual(bySeq, goal) || !reflect.DeepEqual(card, goal) || !slices.ContainsFunc(goals, func(g graph.Goal) bool { return reflect.DeepEqual(g, goal) }) {
		t.Fatalf("related Goal %s = %+v; want %v", id, goal, want)
	}
}

// Retain all Goal/Task definitions and execution values except the edited Goal's related list.
func relatedWorkState(t *testing.T, s *Store, owner string) string {
	ctx := context.Background()
	goals, err := s.Goals(ctx)
	designError(t, err, nil)
	var state []any
	for _, g := range goals {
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
	before := relatedWorkState(t, s, "new")
	for _, target := range []string{"missing", DesignGoal} {
		goal, tasks, edges, err := graph.ParseGoalSpec([]byte(relatedCard("new", fmt.Sprintf(`,"related_goals":["done",%q]`, target))))
		designError(t, err, nil)
		err = s.AddGoal(ctx, goal, tasks, edges)
		var se *graph.SpecError
		if !errors.As(err, &se) || se.Rule != "related_goals_unknown" || se.Path != "$.related_goals[1]" || relatedWorkState(t, s, "new") != before {
			t.Fatalf("registration %s: %v or partial writes", target, err)
		}
	}
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(relatedCard("new", `,"related_goals":["closed","done"]`)))
	designError(t, err, nil)
	tasks[0].GoalID = "wrong-owner"
	if err := s.AddGoal(ctx, goal, tasks, edges); err == nil || relatedWorkState(t, s, "new") != before {
		t.Fatalf("failed Task write left context or Goal: %v", err)
	}
	addGoalText(t, s, relatedCard("new", `,"related_goals":["closed","done"]`))
	assertRelatedGoals(t, s, "new", []string{"closed", "done"})
	goal, tasks, edges, err = s.GoalCard(ctx, "new")
	designError(t, err, nil)
	if len(tasks) != 1 || tasks[0].Status != graph.ReadyStatus || len(edges) != 0 || goal.Priority != 0 || goal.Stopped {
		t.Fatalf("context became execution: %+v %+v %+v", goal, tasks, edges)
	}
	// Compare the pre-existing targets after removing only the new Goal from this fixture.
	_, err = s.db.Exec(`DELETE FROM tasks WHERE goal_id='new'; DELETE FROM goals WHERE id='new'`)
	designError(t, err, nil)
	if relatedWorkState(t, s, "new") != before {
		t.Fatal("registration changed related Goals or execution")
	}
}

func checkRelatedUpdate(t *testing.T) {
	s, path := newExecutionStore(t)
	ctx := context.Background()
	seedRelatedTargets(t, s)
	seedUpdateGoal(t, s)
	control, err := s.ExecutionControl(ctx)
	designError(t, err, nil)
	generation := executionCommand(t, s, control.Generation, "goal", "start", "g")
	_, err = s.SetGoalPriority(ctx, []string{"g", "open"}, generation)
	designError(t, err, nil)
	run := actionRun(t, s, graph.TaskRef{GoalID: "g", ID: "a"}, "implement", "")
	before := relatedWorkState(t, s, "g")
	for _, row := range []struct {
		name, fields string
		want         []string
		count        int
	}{
		{"set", `"related_goals":["closed","done","open"]`, []string{"closed", "done", "open"}, 1},
		{"omit", `"title":"goal"`, []string{"closed", "done", "open"}, 0},
		{"clear", `"related_goals":[]`, []string{}, 1},
		{"no change", `"related_goals":[]`, []string{}, 0},
	} {
		t.Run(row.name, func(t *testing.T) {
			count, err := s.UpdateGoal(ctx, []byte(`{"id":"g","goal":{`+row.fields+`}}`), "human")
			if err != nil || count != row.count {
				t.Fatalf("update: %d %v; want %d", count, err, row.count)
			}
			assertRelatedGoals(t, s, "g", row.want)
			if relatedWorkState(t, s, "g") != before {
				t.Fatal("context update changed definitions, deps, selection, priority or completion")
			}
		})
	}
	checkRelatedNote(t, s, run)
	for _, target := range []string{"missing", DesignGoal} {
		snapshot := goalUpdateSnapshot(t, s)
		patch := fmt.Sprintf(`{"id":"g","goal":{"title":"changed","related_goals":["done",%q]},"update":[{"id":"b","drop_deps":["a"]}],"add":[{"id":"c","title":"C","spec":"s","touches":["core/"]}]}`, target)
		count, err := s.UpdateGoal(ctx, []byte(patch), "human")
		var se *graph.SpecError
		if count != 0 || !errors.As(err, &se) || se.Rule != "related_goals_unknown" || se.Path != "$.goal.related_goals[1]" || goalUpdateSnapshot(t, s) != snapshot {
			t.Fatalf("update refusal: %d %v or partial writes", count, err)
		}
	}
	_, err = s.UpdateGoal(ctx, []byte(`{"id":"g","goal":{"related_goals":["done"]}}`), "human")
	designError(t, err, nil)
	// A writer that knows only the older fields must leave the new column intact.
	_, err = s.db.Exec(`UPDATE goals SET title='old writer',spec='old spec',summary='old summary',defect_of='',design='' WHERE id='g'`)
	designError(t, err, nil)
	_, err = s.UpdateGoal(ctx, []byte(`{"id":"g","goal":{"summary":"new summary"}}`), "human")
	designError(t, err, nil)
	designError(t, s.Close(), nil)
	s, err = Open(path)
	designError(t, err, nil)
	defer s.Close()
	assertRelatedGoals(t, s, "g", []string{"done"})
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
	if string(note.Action.Before["goal"]["related_goals"]) != `["closed","done","open"]` || string(note.Action.Changed["goal"]["related_goals"]) != `[]` {
		t.Fatalf("related change note: %s", events[1].Payload)
	}
}

func checkRelatedDrafts(t *testing.T) {
	s, path := newExecutionStore(t)
	ctx, at := context.Background(), designAt()
	seedRelatedTargets(t, s)
	chat := readyDraft(t, s)
	for _, row := range []struct {
		name, field string
		want        []string
	}{
		{"new", `,"related_goals":["done","closed"]`, []string{"done", "closed"}},
		{"same id omitted", "", []string{"done", "closed"}},
		{"same id replaced", `,"related_goals":["closed"]`, []string{"closed"}},
		{"same id cleared", `,"related_goals":[]`, []string{}},
	} {
		t.Run(row.name, func(t *testing.T) {
			turn, err := s.AcceptDesignTurn(ctx, chat, DesignTurnInput{Text: row.name}, at)
			designError(t, err, nil)
			card := strings.Replace(readyCard, `"title":"Ready design"`, `"title":"Ready design"`+row.field, 1)
			revision, err := s.SaveDesignTurnDraft(ctx, chat, turn.ID, []byte(card), at)
			designError(t, err, nil)
			designError(t, s.AnswerDesignTurn(ctx, turn.ID, 0, "saved", DesignTurnMeta{}, at), nil)
			draftPass(t, s, chat, revision, "pass", "done", "")
			_, err = s.RegisterReadyDesign(ctx, chat, "ready", revision, at)
			designError(t, err, nil)
			designError(t, s.Close(), nil)
			s, err = Open(path)
			designError(t, err, nil)
			assertRelatedGoals(t, s, "ready", row.want)
		})
	}
	defer s.Close()
	turn, err := s.AcceptDesignTurn(ctx, chat, DesignTurnInput{Text: "invalid context"}, at)
	designError(t, err, nil)
	card := strings.Replace(readyCard, `"title":"Ready design"`, `"title":"Ready design","related_goals":["done","missing"]`, 1)
	revision, err := s.SaveDesignTurnDraft(ctx, chat, turn.ID, []byte(card), at)
	designError(t, err, nil)
	designError(t, s.AnswerDesignTurn(ctx, turn.ID, 0, "saved", DesignTurnMeta{}, at), nil)
	draftPass(t, s, chat, revision, "pass", "done", "")
	before := goalUpdateSnapshot(t, s)
	state := relatedWorkState(t, s, "ready")
	drafts, err := s.DesignDrafts(ctx, chat)
	designError(t, err, nil)
	_, err = s.RegisterReadyDesign(ctx, chat, "ready", revision, at)
	var invalid *graph.SpecError
	if !errors.As(err, &invalid) || invalid.Rule != "related_goals_unknown" || invalid.Path != "$.goal.related_goals[1]" {
		t.Fatalf("draft context registration: %v", err)
	}
	afterDrafts, err := s.DesignDrafts(ctx, chat)
	designError(t, err, nil)
	if before != goalUpdateSnapshot(t, s) || state != relatedWorkState(t, s, "ready") || !reflect.DeepEqual(drafts, afterDrafts) {
		t.Fatal("refused draft changed Goal, Task, notes, selection or draft registration")
	}
}

func checkOpenRelatedGoals(t *testing.T) {
	s, path := newExecutionStore(t)
	addGoalText(t, s, seqGoal("g", "a"))
	_, err := s.db.Exec(`ALTER TABLE goals DROP COLUMN related_goals`)
	designError(t, err, nil)
	// Fail the next Open after the related column installation in its schema transaction.
	_, err = s.db.Exec(`PRAGMA ignore_check_constraints=ON; UPDATE run_control SET attempt_choices_active=2; PRAGMA ignore_check_constraints=OFF`)
	designError(t, err, nil)
	designError(t, s.Close(), nil)
	opened, err := Open(path)
	if err == nil {
		opened.Close()
		t.Fatal("Open accepted invalid activation")
	}
	db, err := OpenReadOnly(path)
	if db != nil {
		db.Close()
	}
	if !errors.Is(err, ErrReadSchemaUnsupported) {
		t.Fatalf("failed Open published related column: %v", err)
	}
	// Reopen the fixture without applying schema so the invalid activation can be repaired.
	writer, err := openChanges(writerDSN(path), path)
	designError(t, err, nil)
	_, err = writer.db.Exec(`UPDATE run_control SET attempt_choices_active=0`)
	designError(t, err, nil)
	designError(t, writer.Close(), nil)
	for range 2 {
		s, err = Open(path)
		designError(t, err, nil)
		assertRelatedGoals(t, s, "g", []string{})
		_, err = s.db.Exec(`UPDATE goals SET related_goals=NULL WHERE id='g'`)
		if err == nil {
			t.Fatal("related_goals accepted SQL NULL")
		}
		designError(t, s.Close(), nil)
	}
}

func checkReadRelatedGoals(t *testing.T) {
	s, path := newExecutionStore(t)
	seedRelatedTargets(t, s)
	addGoalText(t, s, relatedCard("g", `,"related_goals":["closed","done"]`))
	designError(t, s.Close(), nil)
	before := readDatabaseBytes(t, path)
	r, err := OpenReadOnly(path)
	designError(t, err, nil)
	assertRelatedGoals(t, r, "g", []string{"closed", "done"})
	designError(t, r.Close(), nil)
	if !bytes.Equal(before, readDatabaseBytes(t, path)) {
		t.Fatal("context reads wrote database")
	}
	s, err = Open(path)
	designError(t, err, nil)
	defer s.Close()
	for _, raw := range []string{`null`, `"done"`, `["done","done"]`, `["g"]`, `not json`} {
		_, err = s.db.Exec(`UPDATE goals SET related_goals=? WHERE id='g'`, raw)
		designError(t, err, nil)
		r, err = OpenReadOnly(path)
		designError(t, err, nil)
		if _, err = r.Goal(context.Background(), "g"); err == nil {
			t.Fatalf("invalid stored context became empty: %s", raw)
		}
		designError(t, r.Close(), nil)
	}
}
