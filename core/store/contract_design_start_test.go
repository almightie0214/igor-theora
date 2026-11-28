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
	selected            []string
	failure             error
}

func TestDesignRegistrationStart(t *testing.T) {
	for _, tc := range []designStartCase{
		{name: "Ready", route: "ready", selected: []string{"G-1/T-1", "G-1/T-2", "G-1/T-3"}},
		{name: "Review", route: "review", selected: []string{"G-1/T-1", "G-1/T-2", "G-1/T-3"}},
		{name: "CrossOff", route: "ready", cross: true, selected: []string{"G-1/T-1", "G-1/T-2", "G-2/T-6", "G-2/T-7", "G-2/T-8"}},
		{name: "CrossOn", route: "ready", cross: true, auto: true, selected: []string{"G-1/T-1", "G-1/T-2", "G-2/T-6", "G-2/T-7", "G-2/T-8"}},
		{name: "AddTask", route: "ready", change: "add", auto: true, selected: []string{"G-1/T-4"}},
		{name: "AddWithPrerequisite", route: "ready", change: "deps", selected: []string{"G-1/T-1", "G-1/T-4"}},
		{name: "FieldsOnly", route: "ready", change: "fields", auto: true},
		{name: "CLIOff", route: "cli", cross: true},
		{name: "CLIOn", route: "cli", cross: true, auto: true, selected: []string{"G-2/T-6", "G-2/T-7", "G-2/T-8"}},
		{name: "DraftChanged", route: "ready", change: "stale", failure: ErrDesignDraftChanged},
		{name: "UpdateRefused", route: "ready", change: "refused"},
		{name: "GenerationFull", route: "review", change: "generation", failure: ErrExecutionSequenceFull},
		{name: "OrderFull", route: "ready", change: "order", cross: true, failure: ErrExecutionSequenceFull},
		{name: "ReservedPredecessorReady", route: "ready", change: "reserved-dep", cross: true, selected: []string{"G-1/T-1", "G-1/T-2", "G-3/T-7", "G-3/T-8", "G-3/T-9"}},
		{name: "ReservedPredecessorReview", route: "review", change: "reserved-dep", cross: true, selected: []string{"G-1/T-1", "G-1/T-2", "G-3/T-7", "G-3/T-8", "G-3/T-9"}},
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
		deps = `["G-1/T-2","G-1/T-3"]`
	}
	if change == "reserved-dep" {
		deps = `["G-1/T-2","G-1/T-3","G-2/T-6"]`
	}
	firstTitle := "One"
	if change == "refused" {
		firstTitle = "Changed"
	}
	updating := change == "add" || change == "deps" || change == "fields" || change == "refused"
	if updating {
		tasks := fmt.Sprintf(`{"id":"T-1","title":%q,"spec":"work","touches":["sample.go"],"deps":%s},{"id":"T-2","title":"Two","spec":"work","touches":["sample.go"],"deps":["T-1"]}`, firstTitle, deps)
		if change == "add" || change == "deps" || change == "refused" {
			extraDeps := `[]`
			if change == "deps" {
				extraDeps = `["T-1"]`
			}
			tasks += fmt.Sprintf(`,{"title":"Extra","spec":"work","touches":["sample.go"],"deps":%s}`, extraDeps)
		}
		return fmt.Sprintf(`{"id":%q,"title":%q,"spec":"work","tasks":[%s]}`, goal, title, tasks)
	}
	tasks := fmt.Sprintf(`{"title":%q,"spec":"work","touches":["sample.go"],"deps":%s},{"title":"Two","spec":"work","touches":["sample.go"],"deps":["1"]}`, firstTitle, deps)
	return fmt.Sprintf(`{"title":%q,"spec":"work","tasks":[%s]}`, title, tasks)
}

func prepareDesignStart(t *testing.T, s *Store, tc designStartCase) (string, string) {
	goal := "G-1"
	if tc.cross {
		addGoalText(t, s, `{"title":"Prior","spec":"work","tasks":[{"title":"Root","spec":"work","touches":["sample.go"]},{"title":"Need","spec":"work","touches":["sample.go"],"deps":["1"]},{"title":"Done","spec":"work","touches":["sample.go"]},{"title":"Other","spec":"work","touches":["sample.go"]}]}`)
		_, err := s.db.Exec(`UPDATE tasks SET status='done' WHERE goal_id='G-1' AND id='T-3'`)
		designError(t, err, nil)
		goal = "G-2"
	}
	if tc.change == "add" || tc.change == "deps" || tc.change == "fields" || tc.change == "refused" {
		addGoalText(t, s, designStartCard("", "Original", "", false))
		_, err := s.db.Exec(`UPDATE goals SET first_request_order=4 WHERE id='G-1'`)
		designError(t, err, nil)
		if tc.change == "fields" {
			_, err := s.db.Exec(`UPDATE tasks SET execution_selected=1,command_generation=3 WHERE goal_id='G-1' AND id='T-2'`)
			designError(t, err, nil)
		}
		if tc.change == "refused" {
			_, err := s.db.Exec(`UPDATE tasks SET status='done' WHERE goal_id='G-1' AND id='T-1'`)
			designError(t, err, nil)
		}
	}
	generation := int64(7)
	if tc.change == "generation" {
		generation = math.MaxInt64
	}
	_, err := s.db.Exec(`UPDATE run_control SET command_generation=?,auto_start=? WHERE id=1`, generation, tc.auto)
	designError(t, err, nil)
	if tc.change == "order" {
		_, err = s.db.Exec(`UPDATE goals SET first_request_order=? WHERE id='G-1'`, int64(math.MaxInt64))
		designError(t, err, nil)
	}
	if tc.change == "reserved-dep" {
		if err := s.AddGoal(context.Background(), graph.Goal{Title: "Compare", Compare: true}, []graph.Task{{Title: "One", Status: graph.ReadyStatus}}, nil); err != nil {
			t.Fatal(err)
		}
		goal = "G-3"
	}
	return goal, designStartCard(goal, "Registered", tc.change, tc.cross)
}

func designStartDraft(t *testing.T, s *Store, card, route string) (int64, int64, int64, string) {
	ctx, at := context.Background(), designAt()
	chat, source := newDesignChat(t, s, "start", at)
	draftID, _, err := s.seedDesignDraft(ctx, chat, "", []byte(card), at)
	designError(t, err, nil)
	if route == "ready" {
		designError(t, s.AnswerDesignTurn(ctx, source, 17, "draft", DesignTurnMeta{}, at), nil)
		result := fmt.Sprintf(`{"draft":%q,"revision":1,"review":{"verdict":"pass"}}`, draftID)
		run := fieldRun(t, s, "design_review", result, false)
		_, err = s.db.Exec(`INSERT INTO design_turns(chat_id,kind,text,created_at,run_id,answer,notice,delivery) VALUES(?,'review','review',?,?,'PASS','ready notice','done')`, chat, timestamp(at), run)
		designError(t, err, nil)
		return chat, 0, run, draftID
	}
	proposal := fmt.Sprintf(`{"draft_action":{"action":"register","draft":%q,"revision":1}}`, draftID)
	run := fieldRun(t, s, "design", proposal, false)
	designError(t, s.AnswerDesignTurnThen(ctx, source, run, "draft", DesignTurnMeta{}, at, &DesignTurnNext{Kind: "review", Text: "review"}), nil)
	turn, err := s.PendingDesignTurns(ctx)
	designError(t, err, nil)
	if len(turn) == 0 || turn[0].Kind != "review" {
		t.Fatal(turn)
	}
	run = fieldRun(t, s, "design_review", "", true)
	_, err = s.ClaimDesignQueue(ctx, chat, turn[0].ID, 0, run, at)
	designError(t, err, nil)
	return chat, turn[0].ID, run, draftID
}

func checkDesignStart(t *testing.T, tc designStartCase) {
	s, _ := newExecutionStore(t)
	ctx := context.Background()
	goal, card := prepareDesignStart(t, s, tc)
	var chat, turn, run int64
	var draftID string
	if tc.route != "cli" {
		chat, turn, run, draftID = designStartDraft(t, s, card, tc.route)
	}
	before := readDesignStartState(t, s)
	started, err := registerDesignStart(t, s, tc, draftID, card, chat, turn, run)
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
		firstTask := "T-1"
		if tc.cross {
			firstTask = "T-6"
			if tc.change == "reserved-dep" {
				firstTask = "T-7"
			}
		}
		_, err := s.SelectExecution(ctx, ExecutionRequest{Scope: "task", Action: "stop", Target: goal + "/" + firstTask, ExpectedGeneration: before.Generation})
		designError(t, err, ErrExecutionGeneration)
		if got := readDesignStartState(t, s); !reflect.DeepEqual(got, after) {
			t.Fatalf("stale request changed DB: %+v", got)
		}
	}
}

func checkDesignStartReservedTarget(t *testing.T, s *Store, before designStartState) {
	ctx := context.Background()
	for _, request := range []ExecutionRequest{
		{Scope: "task", Action: "start", Target: "G-2/T-6", ExpectedGeneration: before.Generation},
		{Scope: "goal", Action: "start", Target: "G-2", ExpectedGeneration: before.Generation},
	} {
		designError(t, s.CheckExecution(ctx, request), graph.ErrExecutionTargetUnknown)
		_, err := s.SelectExecution(ctx, request)
		designError(t, err, graph.ErrExecutionTargetUnknown)
	}
	if after := readDesignStartState(t, s); !reflect.DeepEqual(after, before) {
		t.Fatalf("reserved target changed DB: before=%+v after=%+v", before, after)
	}
}

func registerDesignStart(t *testing.T, s *Store, tc designStartCase, draftID, card string, chat, turn, run int64) (bool, error) {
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
		var goalID string
		var body []byte
		goalID, body, err = s.RegisterReadyDesign(ctx, chat, draftID, revision, at)
		if err == nil {
			g, _, _, parseErr := graph.ParseGoalSpec(body)
			if parseErr != nil || g.ID != goalID {
				t.Fatalf("returned card = %s (goal=%q, err=%v)", body, goalID, parseErr)
			}
		}
	case "review":
		_, started, err := s.BeginDesignReviewRegistration(ctx, chat, turn, run, 1, draftID, DesignTurnMeta{}, at)
		return started, err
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
	ids := []string{"T-1", "T-2", "T-3"}
	if tc.cross {
		ids = []string{"T-6", "T-7", "T-8"}
		if tc.change == "reserved-dep" {
			ids = []string{"T-7", "T-8", "T-9"}
		}
	}
	for _, id := range ids {
		key := goal + "/" + id
		if _, exists := want[key]; !exists {
			want[key] = designStartTask{}
		}
	}
	if tc.change == "add" || tc.change == "deps" {
		want[goal+"/T-4"] = designStartTask{}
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
			prior := wantGoals["G-1"]
			prior.Order = 1
			wantGoals["G-1"] = prior
			order = 2
		}
	}
	wantGoals[goal] = designStartGoal{Title: "Registered", Order: order}
	if !reflect.DeepEqual(after, wantGoals) {
		t.Fatalf("goal DB rows = %+v, want %+v", after, wantGoals)
	}
}
