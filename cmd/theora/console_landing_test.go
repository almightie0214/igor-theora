package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func seedLandingGoal(t *testing.T, s *store.Store, id string, landed bool) {
	ctx := context.Background()
	data := fmt.Sprintf(`{"id":%q,"title":"Goal","spec":"spec","tasks":[{"id":"t","title":"Task","spec":"spec","touches":["t.txt"]}]}`, id)
	g, tasks, edges, err := graph.ParseGoalSpec([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if err = s.AddGoal(ctx, g, tasks, edges); err != nil {
		t.Fatal(err)
	}
	if err = s.SetGoalPR(ctx, id, 7); err != nil {
		t.Fatal(err)
	}
	if err = s.SetGoalIssue(ctx, id, 6); err != nil {
		t.Fatal(err)
	}
	ref := graph.TaskRef{GoalID: id, ID: "t"}
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "task-commit"})
	if landed {
		if err = s.MarkGoalLanded(ctx, id, "main-commit", g.Design); err != nil {
			t.Fatal(err)
		}
	}
}

func appendLandStep(t *testing.T, s *store.Store, id int64, step string) {
	if err := s.AppendEvent(context.Background(), id, "note", `{"land_step":"`+step+`"}`, time.Date(2026, 1, 2, 3, 4, 6, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
}

func TestStatusShowsLandingGoals(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	seedLandingGoal(t, s, "g", false)
	seedLandingGoal(t, s, "waiting", false)
	seedLandingGoal(t, s, "finished", true)
	id := seedRun(t, s, "land", 1)
	appendLandStep(t, s, id, "sync")
	appendLandStep(t, s, id, "review")
	seedRun(t, s, "release", 1) // An unrelated historical run must not replace Goal landing.
	code, text, stderr := invoke(t, dir, "status")
	if code != 0 || stderr != "" {
		t.Fatal(code, stderr)
	}
	for _, want := range []string{"g           landing", "finished    landed", "\nLANDING\n", "g  착륙 중  review  PR #7", "waiting  착륙 대기    PR #7"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q: %s", want, text)
		}
	}
	if got := consoleGet(t, s, dir, "/status"); got != text {
		t.Fatalf("UI status %q != CLI %q", got, text)
	}
	landing := strings.Split(text, "\nLANDING\n")[1]
	if strings.Contains(landing, "finished") || strings.Contains(text, "RELEASE") {
		t.Fatal(text)
	}
	code, text, stderr = invoke(t, dir, "status", "g")
	if code != 0 || stderr != "" || strings.Contains(text, "waiting") || !strings.Contains(text, "review  PR #7") {
		t.Fatal(code, text, stderr)
	}
}

func TestSnapshotGoalLanding(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	seedLandingGoal(t, s, "g", false)
	gitTest(t, dir, "init", "-b", "main")
	gitTest(t, dir, "-c", "user.name=Test", "-c", "user.email=test@example.test", "commit", "--allow-empty", "-m", "init")
	gitTest(t, dir, "remote", "add", "origin", "git@github.com:owner/project.git")
	gitTest(t, dir, "config", "branch.main.remote", "origin")
	gitTest(t, dir, "config", "branch.main.merge", "refs/heads/main")
	gitTest(t, dir, "update-ref", "refs/remotes/origin/main", "HEAD")
	seedEarlierLanding(t, s)
	id := seedRun(t, s, "land", 2)
	for _, step := range []string{"sync", "gate", "review", "sync", "gate"} {
		appendLandStep(t, s, id, step)
	}
	seedRun(t, s, "maestro", 1)
	d, err := consoleSnapshot(context.Background(), s, dir)
	if err != nil {
		t.Fatal(err)
	}
	g := d.Goals[0]
	r := g["landing"].(consoleRow)
	if g["status"] != "landing" || g["pr_url"] != "https://github.com/owner/project/pull/7" || g["issue_url"] != "https://github.com/owner/project/issues/6" {
		t.Fatal(g)
	}
	if r["step"] != "gate" || r["state"] != "running" || r["run"] != id || r["finished_at"] != nil || len(r["steps"].([]string)) != 5 {
		t.Fatal(r)
	}
	if err = s.MarkGoalLanded(context.Background(), "g", "main-head", ""); err != nil {
		t.Fatal(err)
	}
	d, err = consoleSnapshot(context.Background(), s, dir)
	if err != nil || d.Goals[0]["status"] != "landed" {
		t.Fatal(d, err)
	}
}

func seedEarlierLanding(t *testing.T, s *store.Store) {
	ctx := context.Background()
	if err := s.AddTask(ctx, "g", graph.Task{ID: "u", Title: "Earlier", Spec: "spec", Touches: []string{"u.txt"}}); err != nil {
		t.Fatal(err)
	}
	ref := graph.TaskRef{GoalID: "g", ID: "u"}
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "earlier"})
	old, err := s.StartRun(ctx, store.Run{GoalID: "g", TaskID: "u", Stage: "land", Attempt: 1, Round: 1, StartedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(ctx, old, "failed", "release_failed", `{}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func TestLandingReadErrors(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	seedLandingGoal(t, s, "g", false)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := landingOutput(ctx, s, nil, io.Discard); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := consoleRepoURL(ctx, dir, "main"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	reader, writer := io.Pipe()
	reader.Close()
	defer writer.Close()
	if err := landingOutput(context.Background(), s, nil, writer); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal(err)
	}
	id := seedRun(t, s, "land", 1)
	if err := s.FinishRun(context.Background(), id, "succeeded", "", "bad json", store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := consoleSnapshot(context.Background(), s, dir); err == nil || !strings.Contains(err.Error(), "land run") {
		t.Fatal(err)
	}
	// Existing but invalid Git metadata is an execution error, not missing links.
	bad := t.TempDir()
	if err := os.WriteFile(filepath.Join(bad, ".git"), []byte("gitdir: missing\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := consoleRepoURL(context.Background(), bad, "main"); err == nil {
		t.Fatal("Git failure hidden")
	}
}

func TestLandingSnapshotAPI(t *testing.T) {
	t.Parallel()
	dir, s, _, h := writeConsole(t)
	seedLandingGoal(t, s, "g", false)
	id := seedRun(t, s, "land", 1)
	appendLandStep(t, s, id, "sync")
	appendLandStep(t, s, id, "gate")
	response := httptest.NewRecorder()
	h.ServeHTTP(response, httptest.NewRequest("GET", "http://localhost:1234/api/snapshot", nil))
	var data consoleData
	if err := json.Unmarshal(response.Body.Bytes(), &data); err != nil || response.Code != 200 {
		t.Fatal(response.Code, err, response.Body.String())
	}
	g := data.Goals[0]
	row := g["landing"].(map[string]any)
	if g["status"] != "landing" || g["pr"] != float64(7) || row["run"] != float64(id) || row["step"] != "gate" || row["finished_at"] != nil {
		t.Fatal(g)
	}
	if err := os.WriteFile(filepath.Join(dir, ".git"), []byte("gitdir: missing\n"), 0600); err != nil {
		t.Fatal(err)
	}
	response = httptest.NewRecorder()
	h.ServeHTTP(response, httptest.NewRequest("GET", "http://localhost:1234/api/snapshot", nil))
	if response.Code != 500 || !strings.Contains(response.Body.String(), "read upstream remote") {
		t.Fatal(response.Code, response.Body.String())
	}
}

func TestConsoleGoalAddDesign(t *testing.T) {
	t.Parallel()
	for _, cli := range []bool{false, true} {
		t.Run(fmt.Sprint(cli), func(t *testing.T) {
			dir, s, _, h := writeConsole(t)
			design := "# Design\n\n설계 내용"
			for _, tc := range []struct {
				design any
				valid  bool
			}{{design, true}, {strings.Repeat("x", 256*1024+1), false}, {17, false}} {
				body, err := json.Marshal(map[string]any{"id": "design-goal", "title": "Goal", "spec": "spec", "design": tc.design, "tasks": []any{map[string]any{"id": "t", "title": "Task", "spec": "spec", "touches": []string{"t.txt"}}}})
				if err != nil {
					t.Fatal(err)
				}
				if cli {
					path := filepath.Join(dir, "goal.json")
					writeTestFile(t, path, string(body))
					code, _, stderr := invoke(t, dir, "goal", "add", path)
					want := 2
					if tc.valid {
						want = 0
					}
					if code != want {
						t.Fatal(code, stderr)
					}
				} else {
					response := consolePost(h, "/goal/add", string(body))
					want := 400
					if tc.valid {
						want = 200
					}
					if response.Code != want {
						t.Fatal(response.Code, response.Body.String())
					}
				}
				goal, err := s.Goal(context.Background(), "design-goal")
				if err != nil || goal.Design != design {
					t.Fatal(goal, err)
				}
			}
		})
	}
}
