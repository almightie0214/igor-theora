package store

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

type designStartCase struct {
	name, route, change string
	auto, cross         bool
	inactive            bool
	selected            []string
	failure             error
}

func TestDesignRegistrationStart(t *testing.T) {
	for _, tc := range []designStartCase{
		{name: "Ready", route: "ready", selected: []string{"ready/one", "ready/two", "ready/goal-review"}},
		{name: "Review", route: "review", selected: []string{"ready/one", "ready/two", "ready/goal-review"}},
		{name: "CrossOff", route: "ready", cross: true, selected: []string{"prior/root", "prior/need", "ready/one", "ready/two", "ready/goal-review"}},
		{name: "CrossOn", route: "ready", cross: true, auto: true, selected: []string{"prior/root", "prior/need", "ready/one", "ready/two", "ready/goal-review"}},
		{name: "AddTask", route: "ready", change: "add", auto: true, selected: []string{"ready/extra"}},
		{name: "AddWithPrerequisite", route: "ready", change: "deps", selected: []string{"ready/one", "ready/extra"}},
		{name: "FieldsOnly", route: "ready", change: "fields", auto: true},
		{name: "CLIOff", route: "cli", cross: true},
		{name: "CLIOn", route: "cli", cross: true, auto: true, selected: []string{"ready/one", "ready/two", "ready/goal-review"}},
		{name: "ContractZeroReady", route: "ready", inactive: true, cross: true, selected: []string{"prior/root", "prior/need", "ready/one", "ready/two", "ready/goal-review"}},
		{name: "ContractZeroReview", route: "review", inactive: true, cross: true, selected: []string{"prior/root", "prior/need", "ready/one", "ready/two", "ready/goal-review"}},
		{name: "DraftChanged", route: "ready", change: "stale", failure: ErrDesignDraftChanged},
		{name: "UpdateRefused", route: "ready", change: "refused"},
		{name: "GenerationFull", route: "review", change: "generation", failure: ErrExecutionSequenceFull},
		{name: "OrderFull", route: "ready", change: "order", cross: true, failure: ErrExecutionSequenceFull},
		{name: "Reserved", route: "review", change: "reserved", auto: true},
		{name: "ReservedPredecessorReady", route: "ready", change: "reserved-dep", cross: true, selected: []string{"prior/root", "prior/need", "ready/one", "ready/two", "ready/goal-review"}},
		{name: "ReservedPredecessorReview", route: "review", change: "reserved-dep", cross: true, selected: []string{"prior/root", "prior/need", "ready/one", "ready/two", "ready/goal-review"}},
	} {
		t.Run(tc.name, func(t *testing.T) { checkDesignStart(t, tc) })
	}
}

type designStartTask struct {
	Selected   bool
	Generation int64
}

type designStartGoal struct {
	Title string
	Order int64
}

type designStartState struct {
	Tasks      map[string]designStartTask
	Goals      map[string]designStartGoal
	Generation int64
	Auto       bool
}

func readDesignStartState(t *testing.T, s *Store) designStartState {
	state := designStartState{Tasks: map[string]designStartTask{}, Goals: map[string]designStartGoal{}}
	rows, err := s.db.Query(`SELECT goal_id||'/'||id,execution_selected,command_generation FROM tasks`)
	designError(t, err, nil)
	for rows.Next() {
		var key string
		var task designStartTask
		designError(t, rows.Scan(&key, &task.Selected, &task.Generation), nil)
		state.Tasks[key] = task
	}
	designError(t, errors.Join(rows.Err(), rows.Close()), nil)
	rows, err = s.db.Query(`SELECT id,title,first_request_order FROM goals`)
	designError(t, err, nil)
	for rows.Next() {
		var id string
		var goal designStartGoal
		designError(t, rows.Scan(&id, &goal.Title, &goal.Order), nil)
		state.Goals[id] = goal
	}
	designError(t, errors.Join(rows.Err(), rows.Close()), nil)
	designError(t, s.db.QueryRow(`SELECT command_generation,auto_start FROM run_control WHERE id=1`).Scan(&state.Generation, &state.Auto), nil)
	return state
}

func designStartCard(goal, title, change string, cross bool) string {
	deps := `[]`
	if cross {
		deps = `["prior/need","prior/done"]`
	}
	if change == "reserved-dep" {
		deps = `["prior/need","prior/done","theora-sample/one"]`
	}
	firstTitle := "One"
	if change == "refused" {
		firstTitle = "Changed"
	}
	tasks := fmt.Sprintf(`{"id":"one","title":%q,"spec":"work","touches":["sample.go"],"deps":%s},{"id":"two","title":"Two","spec":"work","touches":["sample.go"],"deps":["one"]}`, firstTitle, deps)
	if change == "add" || change == "deps" || change == "refused" {
		extraDeps := `[]`
		if change == "deps" {
			extraDeps = `["one"]`
		}
		tasks += fmt.Sprintf(`,{"id":"extra","title":"Extra","spec":"work","touches":["sample.go"],"deps":%s}`, extraDeps)
	}
	return fmt.Sprintf(`{"id":%q,"title":%q,"spec":"work","tasks":[%s]}`, goal, title, tasks)
}

func prepareDesignStart(t *testing.T, s *Store, tc designStartCase) (string, string) {
	goal := "ready"
	if tc.change == "reserved" {
		goal = "theora-sample"
	}
	if tc.cross {
		addGoalText(t, s, `{"id":"prior","title":"Prior","spec":"work","tasks":[{"id":"root","title":"Root","spec":"work","touches":["sample.go"]},{"id":"need","title":"Need","spec":"work","touches":["sample.go"],"deps":["root"]},{"id":"done","title":"Done","spec":"work","touches":["sample.go"]},{"id":"unrelated","title":"Other","spec":"work","touches":["sample.go"]}]}`)
		_, err := s.db.Exec(`UPDATE tasks SET status='done' WHERE goal_id='prior' AND id='done'`)
		designError(t, err, nil)
	}
	if tc.change == "add" || tc.change == "deps" || tc.change == "fields" || tc.change == "refused" {
		addGoalText(t, s, designStartCard(goal, "Original", "", false))
		_, err := s.db.Exec(`UPDATE goals SET first_request_order=4 WHERE id='ready'`)
		designError(t, err, nil)
		if tc.change == "fields" {
			_, err := s.db.Exec(`UPDATE tasks SET execution_selected=1,command_generation=3 WHERE goal_id='ready' AND id='two'`)
			designError(t, err, nil)
		}
		if tc.change == "refused" {
			_, err := s.db.Exec(`UPDATE tasks SET status='done' WHERE goal_id='ready' AND id='one'`)
			designError(t, err, nil)
		}
	}
	contract, generation := 1, int64(7)
	if tc.inactive {
		contract = 0
	}
	if tc.change == "generation" {
		generation = math.MaxInt64
	}
	_, err := s.db.Exec(`UPDATE run_control SET execution_contract=?,command_generation=?,auto_start=? WHERE id=1`, contract, generation, tc.auto)
	designError(t, err, nil)
	if tc.change == "order" {
		_, err = s.db.Exec(`UPDATE goals SET first_request_order=? WHERE id='prior'`, int64(math.MaxInt64))
		designError(t, err, nil)
	}
	if tc.change == "reserved-dep" {
		addExecutionGoal(t, s, "theora-sample", "one")
	}
	return goal, designStartCard(goal, "Registered", tc.change, tc.cross)
}

func designStartDraft(t *testing.T, s *Store, goal, card, route string) (int64, int64, int64) {
	ctx, at := context.Background(), designAt()
	chat, source := newDesignChat(t, s, "start", at)
	_, err := s.PutDesignDraft(ctx, chat, goal, []byte(card), at)
	designError(t, err, nil)
	if route == "ready" {
		designError(t, s.AnswerDesignTurn(ctx, source, 17, "draft", DesignTurnMeta{}, at), nil)
		result := fmt.Sprintf(`{"goal":%q,"revision":1,"review":{"verdict":"pass"}}`, goal)
		run := fieldRun(t, s, "design_review", result, false)
		_, err = s.db.Exec(`INSERT INTO design_turns(chat_id,kind,text,created_at,run_id,answer,notice,delivery) VALUES(?,'review','review',?,?,'PASS','ready notice','done')`, chat, timestamp(at), run)
		designError(t, err, nil)
		return chat, 0, run
	}
	proposal := fmt.Sprintf(`{"draft_action":{"action":"register","goal":%q,"revision":1}}`, goal)
	run := fieldRun(t, s, "design", proposal, false)
	designError(t, s.AnswerDesignTurnThen(ctx, source, run, "draft", DesignTurnMeta{}, at, &DesignTurnNext{Kind: "review", Text: "review"}), nil)
	turn, err := s.PendingDesignTurn(ctx)
	designError(t, err, nil)
	if turn == nil || turn.Kind != "review" {
		t.Fatal(turn)
	}
	run = fieldRun(t, s, "design_review", "", true)
	_, err = s.ClaimDesignQueue(ctx, chat, turn.ID, 0, run, at)
	designError(t, err, nil)
	return chat, turn.ID, run
}

func checkDesignStart(t *testing.T, tc designStartCase) {
	s, _ := newExecutionStore(t)
	ctx := context.Background()
	goal, card := prepareDesignStart(t, s, tc)
	var chat, turn, run int64
	if tc.route != "cli" {
		chat, turn, run = designStartDraft(t, s, goal, card, tc.route)
	}
	before := readDesignStartState(t, s)
	started, err := registerDesignStart(t, s, tc, goal, card, chat, turn, run)
	if checkDesignStartFailure(t, s, tc, before, err, started, chat, run) {
		return
	}
	designError(t, err, nil)
	wantStarted := tc.route != "cli" && len(tc.selected) > 0
	if tc.route == "review" && started != wantStarted {
		t.Fatalf("started = %v, want %v", started, wantStarted)
	}
	after := readDesignStartState(t, s)
	checkDesignStartRows(t, tc, before, after, goal)
	if tc.change == "reserved-dep" {
		checkDesignStartReservedTarget(t, s, after)
	}
	if tc.route == "ready" {
		want := fmt.Sprintf("Goal %s를 등록했습니다. [Goal 확인](/projects).", goal)
		if wantStarted {
			want = fmt.Sprintf("Goal %s를 등록했습니다. 바로 시작합니다. [Goal 확인](/projects).", goal)
		}
		if notice := turnNotice(t, s, chat, run); notice != want {
			t.Fatalf("notice = %q, want %q", notice, want)
		}
	}
	if wantStarted {
		_, err := s.SelectExecution(ctx, ExecutionRequest{Scope: "task", Action: "stop", Target: goal + "/one", ExpectedGeneration: before.Generation})
		designError(t, err, ErrExecutionGeneration)
		if got := readDesignStartState(t, s); !reflect.DeepEqual(got, after) {
			t.Fatalf("stale request changed DB: %+v", got)
		}
	}
}

func checkDesignStartReservedTarget(t *testing.T, s *Store, before designStartState) {
	ctx := context.Background()
	for _, request := range []ExecutionRequest{
		{Scope: "task", Action: "start", Target: "theora-sample/one", ExpectedGeneration: before.Generation},
		{Scope: "goal", Action: "start", Target: "theora-sample", ExpectedGeneration: before.Generation},
	} {
		designError(t, s.CheckExecution(ctx, request), graph.ErrExecutionTargetUnknown)
		_, err := s.SelectExecution(ctx, request)
		designError(t, err, graph.ErrExecutionTargetUnknown)
	}
	if after := readDesignStartState(t, s); !reflect.DeepEqual(after, before) {
		t.Fatalf("reserved target changed DB: before=%+v after=%+v", before, after)
	}
}

func registerDesignStart(t *testing.T, s *Store, tc designStartCase, goal, card string, chat, turn, run int64) (bool, error) {
	ctx, at := context.Background(), designAt()
	var err error
	switch tc.route {
	case "cli":
		g, tasks, edges, parseErr := graph.ParseGoalSpec([]byte(card))
		designError(t, parseErr, nil)
		err = s.AddGoal(ctx, g, tasks, edges)
	case "ready":
		revision := int64(1)
		if tc.change == "stale" {
			revision = 2
		}
		var body []byte
		body, err = s.RegisterReadyDesign(ctx, chat, goal, revision, at)
		if err == nil && string(body) != card {
			t.Fatalf("returned card = %s", body)
		}
	case "review":
		return s.BeginDesignReviewRegistration(ctx, chat, turn, run, 1, goal, DesignTurnMeta{}, at)
	}
	return false, err
}

func checkDesignStartFailure(t *testing.T, s *Store, tc designStartCase, before designStartState, err error, started bool, chat, run int64) bool {
	if tc.failure == nil && tc.change != "refused" {
		return false
	}
	if tc.change == "refused" {
		var se *graph.SpecError
		if !errors.As(err, &se) || se.Rule != "done_task_changed" {
			t.Fatalf("update refusal = %v", err)
		}
	} else {
		designError(t, err, tc.failure)
	}
	if started {
		t.Fatal("refused registration returned started")
	}
	if after := readDesignStartState(t, s); !reflect.DeepEqual(after, before) {
		t.Fatalf("refused registration changed DB: before=%+v after=%+v", before, after)
	}
	var registered bool
	designError(t, s.db.QueryRow(`SELECT registered_run IS NOT NULL FROM design_drafts WHERE chat_id=?`, chat).Scan(&registered), nil)
	if registered {
		t.Fatal("refused draft linked to Goal")
	}
	if tc.route == "ready" && turnNotice(t, s, chat, run) != "ready notice" {
		t.Fatal("refused registration changed notice")
	}
	return true
}

func checkDesignStartRows(t *testing.T, tc designStartCase, before, after designStartState, goal string) {
	generation := before.Generation
	if len(tc.selected) > 0 && tc.route != "cli" {
		generation++
	}
	if after.Generation != generation || after.Auto != before.Auto {
		t.Fatalf("control = %d/%v, want %d/%v", after.Generation, after.Auto, generation, before.Auto)
	}
	want := before.Tasks
	for _, id := range []string{"one", "two", "goal-review"} {
		key := goal + "/" + id
		if _, exists := want[key]; !exists && tc.change != "reserved" {
			want[key] = designStartTask{}
		}
	}
	if tc.change == "reserved" {
		want[goal+"/one"], want[goal+"/two"] = designStartTask{}, designStartTask{}
	}
	if tc.change == "add" || tc.change == "deps" {
		want[goal+"/extra"] = designStartTask{}
	}
	for _, key := range tc.selected {
		want[key] = designStartTask{Selected: true, Generation: generation}
	}
	if !reflect.DeepEqual(after.Tasks, want) {
		t.Fatalf("task DB rows = %+v, want %+v", after.Tasks, want)
	}
	checkDesignStartGoals(t, tc, before.Goals, after.Goals, goal)
}

func checkDesignStartGoals(t *testing.T, tc designStartCase, wantGoals, after map[string]designStartGoal, goal string) {
	order := int64(0)
	if old, exists := wantGoals[goal]; exists {
		order = old.Order
	}
	if len(tc.selected) > 0 && order == 0 {
		order = 1
		if tc.cross && tc.route != "cli" {
			prior := wantGoals["prior"]
			prior.Order = 1
			wantGoals["prior"] = prior
			order = 2
		}
	}
	wantGoals[goal] = designStartGoal{Title: "Registered", Order: order}
	if !reflect.DeepEqual(after, wantGoals) {
		t.Fatalf("goal DB rows = %+v, want %+v", after, wantGoals)
	}
}
