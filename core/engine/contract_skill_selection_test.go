package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"testing/synctest"
)

func TestSkillSelection(t *testing.T) {
	for _, mode := range []string{"ranked", "off", "failure", "missing", "nan", "out_of_range", "cancel"} {
		t.Run(mode, fixtureBubble(func(t *testing.T) { checkSkillSelection(t, mode) }))
	}
	for _, mode := range []string{"embedding", "embedding_off", "embedding_failure"} {
		t.Run(mode, fixtureBubble(func(t *testing.T) { checkSkillEmbedding(t, mode) }))
	}
	t.Run("cancel_during_judge", checkSkillCancel)
	t.Run("lane_identity", checkSkillLane)
	t.Run("goal_review", checkSkillGoalReview)
	t.Run("no_task", checkSkillNoTask)
	t.Run("candidate_versions", checkSkillVersions)
	t.Run("run_snapshot", checkSkillRun)
}

func checkSkillSelection(t *testing.T, mode string) {
	f := newFixture(t, oneTask(), nil)
	j := skillTestJudge(mode)
	if mode != "off" {
		f.deps.Judge = j
	}
	f.e = New(f.deps)
	a := f.e.newAttempt(f.task("T-1"), nil)
	a.task.Spec = "implement boundary marker"
	a.task.Attempt = 1
	if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
		t.Fatal(err)
	}
	spec := f.e.roleSpec(f.ctx, a, "implementer", f.e.settings())
	ctx := f.ctx
	if mode == "cancel" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		cancel()
	}
	skills := []agent.Skill{{Name: "bb", Description: "second guidance", Body: "SECRET_BODY"}, {Name: "aa", Description: "first guidance", Body: "SECRET_BODY"}}
	got, err := spec.SelectSkills(ctx, skills)
	if mode == "cancel" {
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel: %v", err)
		}
		return
	}
	want := []string{"aa", "bb"}
	if mode == "ranked" {
		want = []string{"aa"}
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("selection=%v want=%v err=%v", got, want, err)
	}
	if mode != "off" {
		if j.calls != 1 || !strings.Contains(j.state, "implement boundary marker") || len(j.questions) != 2 {
			t.Fatalf("judge input: %+v", j)
		}
		wire, _ := json.Marshal(j.questions)
		if strings.Contains(string(wire), "SECRET_BODY") || !strings.Contains(string(wire), "first guidance") {
			t.Fatalf("judge questions: %s", wire)
		}
	}
	checkSkillNote(t, f, a.runID, mode)
}

func checkSkillNote(t *testing.T, f *fixture, id int64, mode string) {
	events, err := f.db.Events(f.ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		var note struct {
			Skills struct {
				Outcome string `json:"outcome"`
			} `json:"skills"`
		}
		if json.Unmarshal([]byte(event.Payload), &note) == nil && note.Skills.Outcome != "" {
			if (note.Skills.Outcome == "ranked") != (mode == "ranked") {
				t.Fatalf("selection note: %s", event.Payload)
			}
			return
		}
	}
	t.Fatal("missing selection note")
}

func checkSkillEmbedding(t *testing.T, mode string) {
	f := newFixture(t, oneTask(), nil)
	j := skillTestJudge("ranked")
	if mode != "embedding_off" {
		f.deps.Judge = j
	}
	embed := &selectionEmbedder{vectors: map[string][]float32{
		"description dd": {4, 3}, "description cc": {3, 4}, "description bb": {-1, 0}, "description aa": {6, 8}, "description ee": {8, 6},
	}}
	if mode == "embedding_failure" {
		embed.err = errors.New("embedding unavailable")
	}
	f.deps.Embedder = embed
	f.e = New(f.deps)
	a := f.e.newAttempt(f.task("T-1"), nil)
	a.task.Spec, a.task.Attempt = "implement boundary marker", 1
	if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
		t.Fatal(err)
	}
	spec := f.e.roleSpec(f.ctx, a, "implementer", f.e.settings())
	skills := []agent.Skill{}
	for _, name := range []string{"dd", "cc", "bb", "aa", "ee"} {
		skills = append(skills, agent.Skill{Name: name, Description: "description " + name, Body: "SECRET_BODY"})
	}
	got, err := spec.SelectSkills(f.ctx, skills)
	want, outcome := []string{"dd", "ee", "aa"}, "ranked"
	if embed.err != nil {
		want, outcome = []string{"aa", "bb", "cc", "dd", "ee"}, "judge_error"
	}
	if err != nil || !reflect.DeepEqual(got, want) || j.calls != 0 {
		t.Fatalf("embedding selection=%v want=%v err=%v judge calls=%d", got, want, err, j.calls)
	}
	if len(embed.queries) != 1 || len(embed.queries[0]) != 1 || !strings.Contains(embed.queries[0][0], "implement boundary marker") {
		t.Fatalf("embedding state=%v", embed.queries)
	}
	if embed.err == nil && !reflect.DeepEqual(embed.documents, [][]string{{"description dd", "description cc", "description bb", "description aa", "description ee"}}) {
		t.Fatalf("embedding documents=%v", embed.documents)
	}
	checkSkillEmbeddingNote(t, f, a.runID, want, outcome)
}

func checkSkillEmbeddingNote(t *testing.T, f *fixture, runID int64, want []string, outcome string) {
	t.Helper()
	events, err := f.db.Events(f.ctx, runID, "note")
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		var note struct {
			Skills *struct {
				Method, Outcome string
				Given           []string
				Scores          map[string]float64
				Input           *judgeInputNote
			} `json:"skills"`
		}
		if json.Unmarshal([]byte(event.Payload), &note) != nil || note.Skills == nil {
			continue
		}
		picked := note.Skills
		if picked.Method != "embedding" || picked.Outcome != outcome || !reflect.DeepEqual(picked.Given, want) || picked.Input != nil {
			t.Fatalf("embedding note=%s", event.Payload)
		}
		if outcome == "ranked" && (len(picked.Scores) != 5 || math.Abs(picked.Scores["aa"]-.6) > 1e-6 || math.Abs(picked.Scores["dd"]-.8) > 1e-6 || picked.Scores["bb"] != -1) {
			t.Fatalf("embedding cosine=%v", picked.Scores)
		}
		return
	}
	t.Fatal("missing embedding selection note")
}

func skillTestJudge(mode string) *testJudge {
	return &testJudge{run: func(ctx context.Context, _ []codex.JudgeQuestion) (map[string]float64, error) {
		switch mode {
		case "failure":
			return nil, errors.New("judge failed")
		case "missing":
			return map[string]float64{"aa": .9}, nil
		case "nan":
			return map[string]float64{"aa": math.NaN(), "bb": .9}, nil
		case "out_of_range":
			return map[string]float64{"aa": .9, "bb": 1.1}, nil
		case "cancel":
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return map[string]float64{"aa": .7, "bb": .699}, nil
	}}
}

func checkSkillCancel(t *testing.T) { synctest.Test(t, bubblecheckSkillCancel) }

func bubblecheckSkillCancel(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	entered := make(chan struct{})
	f.deps.Judge = &testJudge{run: func(ctx context.Context, _ []codex.JudgeQuestion) (map[string]float64, error) {
		close(entered)
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	f.e = New(f.deps)
	a := f.e.newAttempt(f.task("T-1"), nil)
	a.task.Attempt = 1
	if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
		t.Fatal(err)
	}
	spec := f.e.roleSpec(f.ctx, a, "implementer", f.e.settings())
	ctx, cancel := context.WithCancel(f.ctx)
	done := make(chan error, 1)
	go func() {
		_, err := spec.SelectSkills(ctx, []agent.Skill{{Name: "aa", Description: "test"}})
		done <- err
	}()
	select {
	case <-entered:
	case <-f.ctx.Done():
		t.Fatal(f.ctx.Err())
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel: %v", err)
		}
	case <-f.ctx.Done():
		t.Fatal(f.ctx.Err())
	}
}

func checkSkillLane(t *testing.T) { synctest.Test(t, bubblecheckSkillLane) }

func bubblecheckSkillLane(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	f.deps.Judge = passingLessonJudge()
	f.e = New(f.deps)
	a := f.e.newAttempt(f.task("T-1"), nil)
	a.task.Attempt = 1
	if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
		t.Fatal(err)
	}
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.LanesGoal, TaskID: store.LanesTask, ParentRun: a.runID, Stage: "implement", Attempt: 1, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	lane := &laneState{index: 1, runID: id, paths: []string{"src"}}
	spec := f.e.laneSpec(f.ctx, a, lane, []agent.Lane{{Paths: lane.paths, Brief: "work"}}, f.e.settings())
	if _, err := spec.SelectSkills(f.ctx, []agent.Skill{{Name: "aa", Description: "test"}}); err != nil {
		t.Fatal(err)
	}
	events, err := f.db.Events(f.ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) == 0 || !strings.Contains(events[len(events)-1].Payload, `"skills"`) {
		t.Fatalf("lane note: %+v", events)
	}
}

func checkSkillGoalReview(t *testing.T) { synctest.Test(t, bubblecheckSkillGoalReview) }

func bubblecheckSkillGoalReview(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	j := passingLessonJudge()
	f.deps.Judge = j
	f.e = New(f.deps)
	a := f.e.newAttempt(f.task("T-1"), nil)
	a.task.ID, a.task.GoalReview, a.stage = "T-3", true, "goal_review"
	a.task.Spec = "GOAL_REVIEW_WORK"
	a.goalMerges = []goalReviewMerge{{Task: graph.Task{Title: "MERGED_TITLE", Spec: "MERGED_WORK"}}}
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "G-1", TaskID: "T-1", Stage: "implement", Attempt: 1, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	a.runID = id
	spec := f.e.roleSpec(f.ctx, a, "reviewer", f.e.settings())
	if _, err := spec.SelectSkills(f.ctx, []agent.Skill{{Name: "aa", Description: "test"}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(j.state, "GOAL_REVIEW_WORK") || strings.Contains(j.state, "MERGED_WORK") {
		t.Fatalf("goal review input: %q", j.state)
	}
}

func checkSkillVersions(t *testing.T) { synctest.Test(t, bubblecheckSkillVersions) }

func bubblecheckSkillVersions(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	a := f.e.newAttempt(f.task("T-1"), nil)
	a.task.Attempt = 1
	if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
		t.Fatal(err)
	}
	first := a.runID
	for _, digest := range []string{strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("a", 64)} {
		note := map[string]any{"asset_candidate": map[string]string{"owner": fmt.Sprint(first), "kind": "skill", "role": "implementer", "name": "aa", "digest": digest}}
		if err := f.e.writeNote(f.ctx, first, note); err != nil {
			t.Fatal(err)
		}
	}
	spec := f.e.roleSpec(f.ctx, a, "implementer", f.e.settings())
	versions, err := spec.SkillVersions(f.ctx)
	if err != nil || versions["aa"] != strings.Repeat("a", 64) {
		t.Fatalf("latest recorded version=%v err=%v", versions, err)
	}
}

func checkSkillRun(t *testing.T) { synctest.Test(t, bubblecheckSkillRun) }

func bubblecheckSkillRun(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	f.deps.Judge = skillTestJudge("ranked")
	f.e = New(f.deps)
	a := f.e.newAttempt(f.task("T-1"), nil)
	a.task.Attempt = 1
	if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
		t.Fatal(err)
	}
	contract := filepath.Join(f.deps.RoleContractsDir, "implementer", "skills", "aa.md")
	f.write(filepath.Join(".theora", "roles", "implementer", "skills", "aa.md"), "---\ndescription: contract\n---\ncontract body")
	home := t.TempDir()
	dir := filepath.Join(home, "skills", "implementer")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"aa": "home body", "bb": "other body"} {
		if err := os.WriteFile(filepath.Join(dir, name+".md"), []byte("---\ndescription: home\n---\n"+body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	spec := f.e.roleSpec(f.ctx, a, "implementer", f.e.settings())
	spec.AssetHome = home
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, step int) (codex.Response, error) {
		if step == 0 {
			if !strings.Contains(req.Instructions, "aa: contract") || strings.Contains(req.Instructions, "bb: home") {
				t.Fatalf("selection: %s", req.Instructions)
			}
			if err := os.WriteFile(contract, []byte("---\ndescription: changed\n---\nchanged body"), 0600); err != nil {
				t.Fatal(err)
			}
			return response(toolCall("skill", map[string]any{"name": "aa"})), nil
		}
		if !strings.Contains(laneRequestText(req), "contract body") {
			t.Fatalf("skill output: %+v", req.Items)
		}
		return response(laneTerminal("submit")), nil
	})
	result, err := agent.Run(f.ctx, spec)
	if err != nil || result.Submit == nil {
		t.Fatalf("run: %+v %v", result, err)
	}
}

func checkSkillNoTask(t *testing.T) { synctest.Test(t, bubblecheckSkillNoTask) }

func bubblecheckSkillNoTask(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	a := &attemptState{}
	for _, role := range []string{"designer", "reviewer", "retro"} {
		spec := f.e.roleSpec(f.ctx, a, role, f.e.settings())
		if spec.SelectSkills != nil {
			t.Fatalf("%s: taskless selection enabled", role)
		}
	}
	f.write(filepath.Join(".theora", "roles", "reviewer", "agent.md"), strings.Repeat("Follow the task contract. ", 180))
	f.write(filepath.Join(".theora", "roles", "reviewer", "skills", "aa.md"), "---\ndescription: contract\n---\nbody")
	home := t.TempDir()
	dir := filepath.Join(home, "skills", "reviewer")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bb.md"), []byte("---\ndescription: home\n---\nhome body"), 0600); err != nil {
		t.Fatal(err)
	}
	spec := f.e.roleSpec(f.ctx, a, "reviewer", f.e.settings())
	spec.AssetHome, spec.Sink = home, nil
	f.provider.set("/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if !strings.Contains(req.Instructions, "aa: contract") || !strings.Contains(req.Instructions, "bb: home") {
			t.Fatalf("taskless skills: %s", req.Instructions)
		}
		return passReview(), nil
	})
	if _, err := agent.Run(f.ctx, spec); err != nil {
		t.Fatal(err)
	}
}
