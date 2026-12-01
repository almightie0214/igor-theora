package store

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestNumericGoalSpecPatchAndSplit(t *testing.T) {
	t.Run("SchemaNumericAndReservedSeeds", checkSchemaNumericAndReservedSeeds)
	t.Run("NewCardOrdinalsAndReview", checkNewCardOrdinalsAndReview)
	t.Run("PatchOrdinalsAndRejections", checkPatchOrdinalsAndRejections)
	t.Run("DraftRegistrationBackfillsIDs", checkDraftRegistrationBackfillsIDs)
	t.Run("SplitNumericPrerequisites", checkSplitNumericPrerequisites)
	t.Run("UnallocatedSelfDepRejected", checkUnallocatedSelfDepRejected)
	t.Run("ConcurrentRegisterRevertGoalAtomic", checkConcurrentRegisterRevertGoalAtomic)
	t.Run("UpdateDraftOmittedRegisteredDep", checkUpdateDraftOmittedRegisteredDep)
	t.Run("EmptyTasksCardRejected", checkEmptyTasksCardRejected)
}

func checkSchemaNumericAndReservedSeeds(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	now := timestamp(time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC))

	for _, id := range []string{DesignGoal, LanesGoal, WikiGoal} {
		var seq int
		if err := s.db.QueryRowContext(ctx, `SELECT seq FROM goals WHERE id=?`, id).Scan(&seq); err != nil || seq >= 0 {
			t.Fatalf("reserved goal %s: seq=%d err=%v", id, seq, err)
		}
		if err := s.db.QueryRowContext(ctx, `SELECT seq FROM tasks WHERE goal_id=? AND id=?`, id, id).Scan(&seq); err != nil || seq >= 0 {
			t.Fatalf("reserved task %s: seq=%d err=%v", id, seq, err)
		}
	}
	for _, stmt := range []string{
		`INSERT INTO goals(id,title,spec,seq,created_at) VALUES('slug-id','Bad','s',1,'` + now + `')`,
		`INSERT INTO goals(id,title,spec,seq,created_at) VALUES('G-2','Mismatch','s',1,'` + now + `')`,
		`INSERT INTO goals(id,title,spec,seq,created_at) VALUES('-2','Removed','s',-2,'` + now + `')`,
		`INSERT INTO goals(id,title,spec,seq,created_at) VALUES('-4','Removed','s',-4,'` + now + `')`,
		`UPDATE tasks SET goal_review=1 WHERE id='-1'`,
		`INSERT INTO chat_marks(key,goal_id,task_id,at) VALUES('handover:slug/t:1','-1','-1','` + now + `')`,
	} {
		if _, err := s.db.ExecContext(ctx, stmt); err == nil {
			t.Fatalf("schema accepted invalid statement: %s", stmt)
		}
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO chat_marks(key,goal_id,task_id,at) VALUES('handover:G-1/T-1:1','-1','-1',?)`, now); err != nil {
		t.Fatalf("schema rejected valid numeric handover mark: %v", err)
	}
}

func checkNewCardOrdinalsAndReview(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()

	// Both Korean and English titles are accepted without language checks.
	card1 := `{"title":"First Goal 제목","spec":"first goal","tasks":[{"title":"Task One","spec":"do one","touches":["core/a.go"]},{"title":"둘째 작업","spec":"do two","touches":["core/b.go"],"deps":["1"]}]}`
	g1, ts1, e1, err := graph.ParseNewGoalSpec([]byte(card1))
	if err != nil {
		t.Fatalf("ParseNewGoalSpec card1: %v", err)
	}
	created1, assigned1, err := s.RegisterGoal(ctx, g1, ts1, e1)
	if err != nil {
		t.Fatalf("RegisterGoal card1: %v", err)
	}
	if created1.ID != "G-1" || created1.Seq != 1 || len(assigned1) != 3 {
		t.Fatalf("card1 registration: goal=%+v tasks=%+v", created1, assigned1)
	}
	gotIDs := []string{assigned1[0].ID, assigned1[1].ID, assigned1[2].ID}
	if !slices.Equal(gotIDs, []string{"T-1", "T-2", "T-3"}) || !assigned1[2].GoalReview {
		t.Fatalf("card1 task IDs/review: %+v", assigned1)
	}

	// Mark G-1/T-1 done so defect_of can reference it.
	if _, err := s.db.ExecContext(ctx, `UPDATE tasks SET status='done',merged_commit='abc' WHERE goal_id='G-1' AND id='T-1'`); err != nil {
		t.Fatal(err)
	}
	// Cross-goal deps, defect_of, and related_goals use canonical G-<n> / G-<n>/T-<m>.
	card2 := `{"title":"Followup","spec":"s","defect_of":"G-1/T-1","related_goals":["G-1"],"tasks":[{"title":"Fix","spec":"s","touches":["core/c.go"],"deps":["G-1/T-2"]}]}`
	g2, ts2, e2, err := graph.ParseNewGoalSpec([]byte(card2))
	if err != nil {
		t.Fatalf("ParseNewGoalSpec card2: %v", err)
	}
	created2, assigned2, err := s.RegisterGoal(ctx, g2, ts2, e2)
	if err != nil || created2.ID != "G-2" || assigned2[0].ID != "T-4" {
		t.Fatalf("RegisterGoal card2: goal=%+v tasks=%+v err=%v", created2, assigned2, err)
	}
	checkInvalidNewCards(t)
}

func checkInvalidNewCards(t *testing.T) {
	t.Helper()
	for _, bad := range []string{
		`{"id":"G-3","title":"Has ID","spec":"s","tasks":[{"title":"A","spec":"s","touches":["a.go"]}]}`,
		`{"title":"Task ID","spec":"s","tasks":[{"id":"T-1","title":"A","spec":"s","touches":["a.go"]}]}`,
		`{"title":"Slug Dep","spec":"s","tasks":[{"title":"A","spec":"s","touches":["a.go"],"deps":["slug"]}]}`,
		`{"title":"Zero Ord","spec":"s","tasks":[{"title":"A","spec":"s","touches":["a.go"],"deps":["0"]}]}`,
		`{"title":"Bad Defect","spec":"s","defect_of":"slug/t","tasks":[{"title":"A","spec":"s","touches":["a.go"]}]}`,
		`{"title":"Bad Related","spec":"s","related_goals":["slug"],"tasks":[{"title":"A","spec":"s","touches":["a.go"]}]}`,
	} {
		if _, _, _, err := graph.ParseNewGoalSpec([]byte(bad)); err == nil {
			t.Fatalf("ParseNewGoalSpec accepted invalid card: %s", bad)
		}
	}
}

func checkPatchOrdinalsAndRejections(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	g, ts, e, err := graph.ParseNewGoalSpec([]byte(`{"title":"Single","spec":"s","tasks":[{"title":"Base","spec":"s","touches":["core/base.go"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	created, assigned, err := s.RegisterGoal(ctx, g, ts, e)
	if err != nil || created.ID != "G-1" || assigned[0].ID != "T-1" {
		t.Fatalf("seed single goal: %+v %+v %v", created, assigned, err)
	}

	// Patch adds two id-less tasks where add[1] depends on add[0] ("1") and existing T-1 depends on add[1] ("2").
	patch := `{"id":"G-1","add":[{"title":"Added One","spec":"s","touches":["core/a.go"]},{"title":"Added Two","spec":"s","touches":["core/b.go"],"deps":["1"]}],"update":[{"id":"T-1","add_deps":["2"]}]}`
	if _, err := s.UpdateGoal(ctx, []byte(patch), "human"); err != nil {
		t.Fatalf("UpdateGoal ordinal patch: %v", err)
	}
	tasks, err := s.Tasks(ctx, "G-1")
	if err != nil || len(tasks) != 4 {
		t.Fatalf("tasks after patch: %+v %v", tasks, err)
	}
	gotIDs := []string{tasks[0].ID, tasks[1].ID, tasks[2].ID, tasks[3].ID}
	if !slices.Equal(gotIDs, []string{"T-1", "T-2", "T-3", "T-4"}) || !tasks[3].GoalReview {
		t.Fatalf("assigned IDs after patch: %+v", tasks)
	}
	edges, err := s.Edges(ctx, "G-1")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []graph.Edge{
		{GoalID: "G-1", FromGoal: "G-1", From: "T-2", To: "T-3"},
		{GoalID: "G-1", FromGoal: "G-1", From: "T-3", To: "T-1"},
		{GoalID: "G-1", FromGoal: "G-1", From: "T-1", To: "T-4"},
	} {
		if !slices.Contains(edges, want) {
			t.Fatalf("missing edge %+v in %+v", want, edges)
		}
	}
	checkInvalidPatches(t, s)
}

func checkInvalidPatches(t *testing.T, s *Store) {
	t.Helper()
	ctx := context.Background()
	for _, bad := range []string{
		`{"id":"slug","add":[{"title":"X","spec":"s","touches":["x.go"]}]}`,
		`{"id":"G-1","add":[{"id":"T-9","title":"X","spec":"s","touches":["x.go"]}]}`,
		`{"id":"G-1","update":[{"id":"T-1","add_deps":["slug"]}]}`,
		`{"id":"G-1","update":[{"id":"T-1","drop_deps":["1"]}]}`,
	} {
		if _, err := s.UpdateGoal(ctx, []byte(bad), "human"); err == nil {
			t.Fatalf("UpdateGoal accepted invalid patch: %s", bad)
		}
	}
}

func checkDraftRegistrationBackfillsIDs(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	at := time.Date(2026, 11, 28, 1, 0, 0, 0, time.UTC)
	chat, turn := newDesignChat(t, s, "Design", at)
	body := []byte(`{"title":"Draft Goal","spec":"spec","tasks":[{"title":"First","spec":"s","touches":["core/a.go"]},{"title":"Second","spec":"s","touches":["core/b.go"],"deps":["1"]}]}`)
	draftID, rev, err := s.saveDesignDraft(ctx, chat, turn, "", body, at)
	if err != nil || draftID != "D-1" || rev != 1 {
		t.Fatalf("saveDesignDraft new: id=%q rev=%d err=%v", draftID, rev, err)
	}
	seedPassedDesignReview(t, s, chat, draftID, rev, at)
	goalID, updatedBody, err := s.RegisterReadyDesign(ctx, chat, draftID, rev, at.Add(time.Minute))
	if err != nil || goalID != "G-1" {
		t.Fatalf("RegisterReadyDesign: goal=%q err=%v", goalID, err)
	}
	assertDraftBackfilled(t, s, chat, draftID, updatedBody, "G-1", []string{"T-1", "T-2"}, []string{"T-1"})

	// Update draft referencing existing T-1 and a new id-less task at card index 2 ("2").
	upd := []byte(`{"id":"G-1","title":"Draft Goal","spec":"spec","tasks":[{"id":"T-1","title":"First","spec":"s","touches":["core/a.go"],"deps":["2"]},{"title":"Third","spec":"s","touches":["core/c.go"]}]}`)
	_, rev2, err := s.saveDesignDraft(ctx, chat, turn, draftID, upd, at.Add(2*time.Minute))
	if err != nil || rev2 != 2 {
		t.Fatalf("saveDesignDraft update: rev=%d err=%v", rev2, err)
	}
	seedPassedDesignReview(t, s, chat, draftID, rev2, at.Add(3*time.Minute))
	goalID2, updatedBody2, err := s.RegisterReadyDesign(ctx, chat, draftID, rev2, at.Add(4*time.Minute))
	if err != nil || goalID2 != "G-1" {
		t.Fatalf("RegisterReadyDesign update: goal=%q err=%v", goalID2, err)
	}
	assertDraftBackfilled(t, s, chat, draftID, updatedBody2, "G-1", []string{"T-1", "T-4"}, nil)
}

func seedPassedDesignReview(t *testing.T, s *Store, chat int64, draftID string, rev int64, at time.Time) {
	t.Helper()
	ctx := context.Background()
	run, err := s.StartRun(ctx, Run{GoalID: DesignGoal, TaskID: DesignTask, Attempt: 1, Round: 1, Stage: "design_review", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	result, _ := json.Marshal(map[string]any{"draft": draftID, "revision": rev, "review": map[string]any{"verdict": "pass"}})
	if err := s.FinishRun(ctx, run, "succeeded", "", string(result), at); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO design_turns(chat_id,kind,text,created_at,delivery,answer,answered_at,run_id) VALUES(?,'review','review',?,'done','pass',?,?)`, chat, timestamp(at), timestamp(at), run); err != nil {
		t.Fatal(err)
	}
}

func assertDraftBackfilled(t *testing.T, s *Store, chat int64, draftID string, body []byte, wantGoal string, wantTaskIDs, wantSecondDeps []string) {
	t.Helper()
	var savedGoal, savedBody, chatDraft string
	if err := s.db.QueryRow(`SELECT COALESCE(goal_id,''),body FROM design_drafts WHERE chat_id=? AND id=?`, chat, draftID).Scan(&savedGoal, &savedBody); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow(`SELECT draft FROM design_chats WHERE id=?`, chat).Scan(&chatDraft); err != nil {
		t.Fatal(err)
	}
	if savedGoal != wantGoal || savedBody != string(body) || chatDraft != string(body) {
		t.Fatalf("draft backfill mismatch: goal=%q saved=%s chat=%s", savedGoal, savedBody, chatDraft)
	}
	var card struct {
		ID    string `json:"id"`
		Tasks []struct {
			ID   string   `json:"id"`
			Deps []string `json:"deps"`
		} `json:"tasks"`
	}
	if err := json.Unmarshal(body, &card); err != nil {
		t.Fatal(err)
	}
	if card.ID != wantGoal || len(card.Tasks) != len(wantTaskIDs) {
		t.Fatalf("rewritten card: %+v", card)
	}
	for i, want := range wantTaskIDs {
		if card.Tasks[i].ID != want {
			t.Fatalf("task[%d].id=%q want %q", i, card.Tasks[i].ID, want)
		}
	}
	if len(wantSecondDeps) > 0 && !slices.Equal(card.Tasks[1].Deps, wantSecondDeps) {
		t.Fatalf("task[1].deps=%v want %v", card.Tasks[1].Deps, wantSecondDeps)
	}
}

func checkSplitNumericPrerequisites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "split.sqlite3")
	s, ref := newSplitStore(t, path, false)
	ctx := context.Background()
	at := time.Date(2026, 11, 28, 2, 0, 0, 0, time.UTC)

	badChoice, badRun := storedSplitChoice(t, s, ref, `[{"id":"T-99","title":"Bad","spec":"s","touches":["core/x.go"]}]`)
	if err := s.ApplyAttemptSplit(ctx, ref, badChoice, badRun, at); err == nil {
		t.Fatal("ApplyAttemptSplit accepted split task with explicit id")
	} else {
		var se *graph.SpecError
		if !errors.As(err, &se) || se.Rule != "id" {
			t.Fatalf("expected id SpecError, got %v", err)
		}
	}

	choice, run := storedSplitChoice(t, s, ref, `[{"title":"Prep","spec":"prep","touches":["core/a.go"]},{"title":"Wire","spec":"wire","deps":["1"],"touches":["core/b.go"]}]`)
	if err := s.ApplyAttemptSplit(ctx, ref, choice, run, at.Add(time.Minute)); err != nil {
		t.Fatalf("ApplyAttemptSplit numeric: %v", err)
	}
	tasks, err := s.Tasks(ctx, ref.GoalID)
	if err != nil || len(tasks) != 4 {
		t.Fatalf("tasks after split: %+v %v", tasks, err)
	}
	edges, err := s.Edges(ctx, ref.GoalID)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []graph.Edge{
		{GoalID: ref.GoalID, FromGoal: ref.GoalID, From: tasks[1].ID, To: tasks[2].ID},
		{GoalID: ref.GoalID, FromGoal: ref.GoalID, From: tasks[1].ID, To: ref.ID},
		{GoalID: ref.GoalID, FromGoal: ref.GoalID, From: tasks[2].ID, To: ref.ID},
	} {
		if !slices.Contains(edges, want) {
			t.Fatalf("missing split edge %+v in %+v", want, edges)
		}
	}
}

func checkUnallocatedSelfDepRejected(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	at := time.Date(2026, 11, 28, 3, 0, 0, 0, time.UTC)

	badCards := []struct {
		name, body string
	}{
		{"self-future-G1-T1", `{"title":"목표","spec":"s","tasks":[{"title":"작업","spec":"s","touches":["a.go"],"deps":["G-1/T-1"]}]}`},
		{"sibling-future-G1-T2", `{"title":"목표","spec":"s","tasks":[{"title":"작업1","spec":"s","touches":["a.go"],"deps":["G-1/T-2"]},{"title":"작업2","spec":"s","touches":["b.go"]}]}`},
		{"auto-review-future-G1-T3", `{"title":"목표","spec":"s","tasks":[{"title":"작업1","spec":"s","touches":["a.go"],"deps":["G-1/T-3"]},{"title":"작업2","spec":"s","touches":["b.go"]}]}`},
	}
	for _, tc := range badCards {
		assertUnallocatedCardRejected(t, s, tc.name, tc.body)
	}
	// Same invalid card registered through design draft must also fail atomically.
	chat, turn := newDesignChat(t, s, "Self dep draft", at)
	draftID, rev, err := s.saveDesignDraft(ctx, chat, turn, "", []byte(badCards[0].body), at)
	if err != nil {
		t.Fatal(err)
	}
	seedPassedDesignReview(t, s, chat, draftID, rev, at)
	_, _, err = s.RegisterReadyDesign(ctx, chat, draftID, rev, at.Add(time.Minute))
	assertSpecErrorRule(t, "RegisterReadyDesign self dep", err, "missing_dependency")
	assertGoalCount(t, s, 0)

	// Positive control: registered G-1/T-1 can be depended on by G-2.
	mustRegisterNewCard(t, s, `{"title":"Base","spec":"s","tasks":[{"title":"Work","spec":"s","touches":["a.go"]}]}`, "G-1")
	mustRegisterNewCard(t, s, `{"title":"Next","spec":"s","tasks":[{"title":"Follow","spec":"s","touches":["b.go"],"deps":["G-1/T-1"]}]}`, "G-2")
}

func assertUnallocatedCardRejected(t *testing.T, s *Store, name, body string) {
	t.Helper()
	g, ts, es, err := graph.ParseNewGoalSpec([]byte(body))
	if err != nil {
		t.Fatalf("%s parse: %v", name, err)
	}
	_, _, err = s.RegisterGoal(context.Background(), g, ts, es)
	assertSpecErrorRule(t, name, err, "missing_dependency")
	assertGoalCount(t, s, 0)
}

func assertSpecErrorRule(t *testing.T, label string, err error, rule string) {
	t.Helper()
	var se *graph.SpecError
	if !errors.As(err, &se) || se.Rule != rule {
		t.Fatalf("%s: got %v, want SpecError(%s)", label, err, rule)
	}
}

func assertGoalCount(t *testing.T, s *Store, want int) {
	t.Helper()
	goals, err := s.Goals(context.Background())
	if err != nil || len(goals) != want {
		t.Fatalf("goals count=%d want=%d (goals=%+v err=%v)", len(goals), want, goals, err)
	}
}

func mustRegisterNewCard(t *testing.T, s *Store, body, wantGoalID string) {
	t.Helper()
	g, ts, es, err := graph.ParseNewGoalSpec([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	created, _, err := s.RegisterGoal(context.Background(), g, ts, es)
	if err != nil || created.ID != wantGoalID {
		t.Fatalf("RegisterGoal(%s): goal=%+v err=%v", wantGoalID, created, err)
	}
}

func checkConcurrentRegisterRevertGoalAtomic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "revert-race.sqlite3")
	s1, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s1.Close()
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()

	ctx := context.Background()
	target, tasks, err := s1.RegisterGoal(ctx, graph.Goal{Title: "Target", Spec: "s"}, []graph.Task{
		{Title: "Work", Spec: "s", Touches: []string{"core/a.go"}, Status: graph.ReadyStatus},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	makeRevert := func() (graph.Goal, []graph.Task, []graph.Edge) {
		return graph.Goal{Title: "Revert", Spec: "revert " + target.ID}, []graph.Task{
			{ID: "1", Title: "Revert work", Spec: "revert", Touches: []string{"core/a.go"}, Reverts: target.ID + "/" + tasks[0].ID, Status: graph.ReadyStatus},
		}, nil
	}

	start := make(chan struct{})
	type outcome struct {
		goal graph.Goal
		err  error
	}
	results := make([]outcome, 2)
	var wg sync.WaitGroup
	for i, conn := range []*Store{s1, s2} {
		wg.Add(1)
		go func(idx int, st *Store) {
			defer wg.Done()
			g, ts, es := makeRevert()
			<-start
			created, _, regErr := st.RegisterRevertGoal(ctx, target.ID, g, ts, es)
			results[idx] = outcome{goal: created, err: regErr}
		}(i, conn)
	}
	close(start)
	wg.Wait()

	var winner string
	var dup *RevertGoalExistsError
	for _, res := range results {
		if res.err == nil {
			if winner != "" {
				t.Fatalf("both concurrent revert registrations succeeded: %s and %s", winner, res.goal.ID)
			}
			winner = res.goal.ID
			continue
		}
		if !errors.As(res.err, &dup) {
			t.Fatalf("unexpected concurrent revert error: %v", res.err)
		}
	}
	if winner != "G-2" || dup == nil || dup.GoalID != winner {
		t.Fatalf("concurrent revert outcomes: winner=%q dup=%+v", winner, dup)
	}
	goals, err := s1.Goals(ctx)
	if err != nil || len(goals) != 2 {
		t.Fatalf("expected exactly 2 goals (target + single revert), got %+v %v", goals, err)
	}
}

func checkUpdateDraftOmittedRegisteredDep(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	at := time.Date(2026, 11, 28, 4, 0, 0, 0, time.UTC)

	mustRegisterNewCard(t, s, `{"title":"목표","spec":"s","tasks":[{"title":"기존 작업","spec":"s","touches":["core/a.go"]}]}`, "G-1")
	chat, turn := newDesignChat(t, s, "Update omitted", at)

	// Missing registered T-99 must fail atomically at registration against DB.
	draftID, err := tryRegisterDraftBody(t, s, chat, turn, "", `{"id":"G-1","title":"목표","spec":"s","tasks":[{"title":"없는 선행","spec":"s","touches":["core/x.go"],"deps":["T-99"]}]}`, at)
	assertSpecErrorRule(t, "nonexistent omitted T-99", err, "missing_dependency")

	// Valid partial update draft omitting T-1 and chaining two new tasks: T-1 -> 1 -> 2.
	validUpd := []byte(`{"id":"G-1","title":"목표","spec":"s","tasks":[{"title":"추가 작업","spec":"s","touches":["core/b.go"],"deps":["T-1"]},{"title":"후속 작업","spec":"s","touches":["core/c.go"],"deps":["1"]}]}`)
	_, rev2, err := s.saveDesignDraft(ctx, chat, turn, draftID, validUpd, at.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	seedPassedDesignReview(t, s, chat, draftID, rev2, at.Add(3*time.Minute))
	goalID, updatedBody, err := s.RegisterReadyDesign(ctx, chat, draftID, rev2, at.Add(4*time.Minute))
	if err != nil || goalID != "G-1" {
		t.Fatalf("RegisterReadyDesign partial update: goal=%q err=%v", goalID, err)
	}
	assertDraftBackfilled(t, s, chat, draftID, updatedBody, "G-1", []string{"T-2", "T-3"}, []string{"T-2"})
	assertGoalTaskCountAndEdges(t, s, "G-1", 4, []graph.Edge{
		{GoalID: "G-1", FromGoal: "G-1", From: "T-1", To: "T-2"},
		{GoalID: "G-1", FromGoal: "G-1", From: "T-2", To: "T-3"},
	})

	// Cycle through omitted T-2 (T-1 -> T-2 exists; draft updates T-1 to depend on omitted T-2) must fail atomically.
	_, err = tryRegisterDraftBody(t, s, chat, turn, draftID, `{"id":"G-1","title":"목표","spec":"s","tasks":[{"id":"T-1","title":"기존 작업","spec":"s","touches":["core/a.go"],"deps":["T-2"]}]}`, at.Add(5*time.Minute))
	assertSpecErrorRule(t, "cycle through omitted T-2", err, "cycle")
}

func tryRegisterDraftBody(t *testing.T, s *Store, chat, turn int64, draftID, body string, at time.Time) (string, error) {
	t.Helper()
	ctx := context.Background()
	id, rev, err := s.saveDesignDraft(ctx, chat, turn, draftID, []byte(body), at)
	if err != nil {
		t.Fatal(err)
	}
	seedPassedDesignReview(t, s, chat, id, rev, at)
	_, _, err = s.RegisterReadyDesign(ctx, chat, id, rev, at.Add(time.Minute))
	return id, err
}

func assertGoalTaskCountAndEdges(t *testing.T, s *Store, goalID string, wantTasks int, wantEdges []graph.Edge) {
	t.Helper()
	ctx := context.Background()
	tasks, err := s.Tasks(ctx, goalID)
	if err != nil || len(tasks) != wantTasks {
		t.Fatalf("tasks(%s): got %d want %d (%+v %v)", goalID, len(tasks), wantTasks, tasks, err)
	}
	edges, err := s.Edges(ctx, goalID)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range wantEdges {
		if !slices.Contains(edges, want) {
			t.Fatalf("missing edge %+v in %+v", want, edges)
		}
	}
}

func checkEmptyTasksCardRejected(t *testing.T) {
	s := newStore(t)
	at := time.Date(2026, 11, 28, 5, 0, 0, 0, time.UTC)
	chat, turn := newDesignChat(t, s, "Empty tasks draft", at)
	for i, body := range []string{
		`{"title":"새 목표","spec":"구현할 결과","tasks":[]}`,
		`{"title":"새 목표","spec":"구현할 결과"}`,
	} {
		_, _, _, parseErr := graph.ParseNewGoalSpec([]byte(body))
		assertSpecErrorRule(t, "ParseNewGoalSpec empty tasks", parseErr, "tasks_required")
		_, err := tryRegisterDraftBody(t, s, chat, turn, "", body, at.Add(time.Duration(i)*time.Minute))
		assertSpecErrorRule(t, "RegisterReadyDesign empty tasks", err, "tasks_required")
		assertGoalCount(t, s, 0)
	}
}
