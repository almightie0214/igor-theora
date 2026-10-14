package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func newCompareFixture(t *testing.T, ids ...string) *fixture {
	f := newFixture(t, nil, nil)
	f.goalID = "theora-compare-x"
	var tasks []graph.Task
	for i, id := range ids {
		meta := compareMeta{Source: "source/t1", Pair: i/2 + 1, Base: f.base, Arm: id,
			Role: Role{Provider: "codex", Model: "arm-a", ContextTokens: 166667}}
		data, err := json.Marshal(meta)
		if err != nil {
			t.Fatal(err)
		}
		tasks = append(tasks, graph.Task{GoalID: f.goalID, ID: id, Status: graph.Pending, Title: id, Spec: "Implement " + id, Touches: []string{"t1.txt"}, Compare: string(data)})
	}
	if err := f.db.AddGoal(f.ctx, graph.Goal{ID: f.goalID, Title: "Compare", Spec: "Offline arms"}, tasks, nil); err != nil {
		t.Fatal(err)
	}
	return f
}

func checkCompareDone(t *testing.T, f *fixture, id, base, main string) {
	task := f.task(id)
	runs := f.runs(id)
	reviews := runsAt(runs, "review")
	if task.Status != graph.Done || len(reviews) == 0 || task.MergedCommit != reviews[len(reviews)-1].CandidateCommit || task.MergedCommit == "" {
		t.Fatalf("compare completion: task=%+v runs=%+v", task, runs)
	}
	if len(runsAt(runs, "merge")) != 0 || len(f.calls("PushCommit")) != 0 || f.publishedHead() != main {
		t.Fatal("compare published to main", runs, f.publishedHead())
	}
	for _, run := range runs {
		if run.Stage != "prepare" && run.BaseCommit != base {
			t.Errorf("base moved: %+v", run)
		}
		events, err := f.db.Events(f.ctx, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		if readCaptureSync(events) != nil {
			t.Fatal("compare capture synced main", events)
		}
	}
	path, _ := f.e.taskTree(task, task.Attempt)
	for _, name := range []string{path, path + ".owner", f.e.attemptOutputs(task, task.Attempt)} {
		if _, err := os.Lstat(name); !os.IsNotExist(err) {
			t.Errorf("not collected: %s: %v", name, err)
		}
	}
}

func TestE2ECompareAuthWatchesArmProviders(t *testing.T) {
	t.Parallel()
	for _, status := range []string{"error", "failed", "incomplete"} {
		t.Run(status, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, nil, nil)
			f.goalID = "theora-compare-auth"
			primary, unlisted, failCalls := "codex", "xai", 1
			if status == "incomplete" {
				primary, unlisted, failCalls = "xai", "codex", 2
			}
			fallback := []codex.Target{{Provider: "claude", Model: "arm-fallback", Effort: "high"}}
			meta := compareMeta{Source: "source/t1", Pair: 1, Base: f.base, Arm: "a",
				Role: Role{Provider: primary, Model: "arm-a", ContextTokens: 166667, Fallback: fallback}}
			data, err := json.Marshal(meta)
			if err != nil {
				t.Fatal(err)
			}
			task := graph.Task{GoalID: f.goalID, ID: "t1", Title: "Arm", Spec: "Implement", Status: graph.Pending, Touches: []string{"t1.txt"}, Compare: string(data)}
			if err := f.db.AddGoal(f.ctx, graph.Goal{ID: f.goalID, Title: "Compare", Spec: "Auth"}, []graph.Task{task}, nil); err != nil {
				t.Fatal(err)
			}
			stamp := f.clock.Now()
			setAuthFileTime(t, f.dir, primary, stamp)
			setAuthFileTime(t, f.dir, "claude", stamp)
			f.provider.set("t1/arm-a", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
				if req.Provider != primary || !reflect.DeepEqual(req.Fallback, fallback) {
					t.Error("arm request lost provider list", req.Provider, req.Fallback)
				}
				if n >= failCalls {
					return writeSubmit("t1.txt", "authenticated\n"), nil
				}
				if status == "error" {
					return codex.Response{}, &codex.ErrProviderRejected{Status: 401, Body: "all arm providers rejected"}
				}
				return codex.Response{Status: status, Error: "all arm providers rejected"}, nil
			})
			f.until(func() bool {
				return f.task("t1").Status == graph.ReadyStatus && f.provider.count("t1/arm-a") == failCalls
			})
			implement := runsAt(f.runs("t1"), "implement")
			if len(implement) != 1 || implement[0].Failure != graph.ProviderRejected || f.e.canStart() || readState(t, f).AuthPaused == nil {
				t.Fatal("arm rejection did not durably pause admission", implement)
			}
			if paused := readState(t, f).AuthPaused; paused.Provider != primary {
				t.Fatal("pause used configured provider instead of arm provider", paused)
			}
			setAuthFileTime(t, f.dir, unlisted, stamp.Add(time.Hour))
			if f.e.canStart() {
				t.Fatal("unlisted provider lifted arm pause")
			}
			setAuthFileTime(t, f.dir, "claude", stamp.Add(2*time.Hour))
			if !f.e.canStart() || readState(t, f).AuthPaused != nil {
				t.Fatal("arm-only fallback auth change did not lift admission pause")
			}
			// A subsequent reviewer rejection must not retain the arm's auth list.
			f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
				if n == 0 {
					return codex.Response{}, &codex.ErrProviderRejected{Status: 401, Body: "reviewer rejected"}
				}
				return passPacketReview(req), nil
			})
			f.until(func() bool { return f.task("t1").Status == graph.ReadyStatus && f.provider.count("t1/reviewer") == 1 })
			setAuthFileTime(t, f.dir, "claude", stamp.Add(3*time.Hour))
			if f.e.canStart() {
				t.Fatal("arm list leaked into reviewer auth pause")
			}
			setAuthFileTime(t, f.dir, "codex", stamp.Add(4*time.Hour))
			f.done()
			if f.task("t1").Attempt != 1 || f.provider.count("t1/implementer") != 0 {
				t.Fatal("auth failure consumed attempt or lost arm model", f.task("t1"))
			}
			checkCompareDone(t, f, "t1", f.base, f.base)
		})
	}
}

func TestE2ECompareAttemptPinsBaseAndModel(t *testing.T) {
	t.Parallel()
	f := newCompareFixture(t, "t1")
	base := f.base
	main := f.commit(map[string]string{"main-only.txt": "original answer\n", "theora.gate.json": gateFile(childArgs("fail"))})
	f.moveMain(main)
	f.provider.set("t1/arm-a", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		run := runsAt(f.runs("t1"), "implement")[0]
		if req.Model != "arm-a" || run.BaseCommit != base || f.treeHead(run.Worktree) != base {
			t.Error("opening implement lost pin", req.Model, run)
		}
		if _, err := os.Stat(filepath.Join(run.Worktree, "main-only.txt")); !os.IsNotExist(err) {
			t.Error("main answer reached arm", err)
		}
		requireText(t, requestText(req), "base_commit: "+base)
		if err := os.MkdirAll(f.e.attemptOutputs(f.task("t1"), 1), 0755); err != nil {
			t.Error(err)
		}
		return writeSubmit("t1.txt", "arm answer\n"), nil
	})
	f.done()
	if got := modelsForRun(t, f, runsAt(f.runs("t1"), "review")[0].ID); !reflect.DeepEqual(got, []string{"reviewer"}) {
		t.Fatal("reviewer model", got)
	}
	if f.provider.count("t1/implementer") != 0 {
		t.Fatal("used configured implementer")
	}
	checkCompareDone(t, f, "t1", base, main)
}

func holdCompareArm(f *fixture, id string) chan struct{} {
	release := make(chan struct{})
	f.provider.set(id+"/arm-a", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		select {
		case <-release:
			return writeSubmit(id+".txt", "arm\n"), nil
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	return release
}

func checkCompareStates(t *testing.T, f *fixture, running ...string) {
	tasks, err := f.db.Tasks(f.ctx, f.goalID)
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range tasks {
		want := false
		for _, id := range running {
			want = want || task.ID == id
		}
		if (task.Status == graph.Running) != want {
			t.Errorf("running=%v task=%+v", running, task)
		}
	}
}

func TestE2ECompareArmsStartTogether(t *testing.T) {
	t.Parallel()
	t.Run("slots", func(t *testing.T) {
		t.Parallel()
		f := newCompareFixture(t, "p1-a", "p1-b", "p2-b", "p2-a")
		a, b := holdCompareArm(f, "p1-a"), holdCompareArm(f, "p1-b")
		c, d := holdCompareArm(f, "p2-b"), holdCompareArm(f, "p2-a")
		f.tick()
		checkCompareStates(t, f, "p1-a", "p1-b")
		close(a)
		f.until(func() bool { return f.task("p1-a").Status == graph.Done })
		checkCompareStates(t, f, "p1-b")
		f.tick()
		if len(f.runs("p2-b"))+len(f.runs("p2-a")) != 0 {
			t.Fatal("second pair started with one slot")
		}
		close(b)
		f.until(func() bool { return f.task("p1-b").Status == graph.Done })
		checkCompareStates(t, f, "p2-b", "p2-a")
		close(c)
		close(d)
		f.done()
	})
	t.Run("ordinary occupancy", func(t *testing.T) {
		t.Parallel()
		f := newCompareFixture(t, "t1", "t2")
		if err := f.db.AddGoal(f.ctx, graph.Goal{ID: "ordinary", Title: "Ordinary", Spec: "Overlap", Issue: 1}, []graph.Task{{GoalID: "ordinary", ID: "normal", Status: graph.Pending, Title: "Normal", Spec: "Overlap", Touches: []string{"t1.txt"}}}, nil); err != nil {
			t.Fatal(err)
		}
		r := graph.TaskRef{GoalID: "ordinary", ID: "normal"}
		task, err := f.db.Task(f.ctx, r)
		if err != nil {
			t.Fatal(err)
		}
		for _, ev := range []graph.Event{{Kind: graph.DependenciesDone, AllDependenciesDone: true}} {
			tr, err := graph.Next(task, ev)
			if err != nil {
				t.Fatal(err)
			}
			if err := f.db.ApplyTransition(f.ctx, r, tr, f.clock.Now()); err != nil {
				t.Fatal(err)
			}
			task, err = f.db.Task(f.ctx, r)
			if err != nil {
				t.Fatal(err)
			}
		}
		// Launch a real engine attempt and hold its provider request.
		entered := make(chan struct{})
		f.provider.set("normal/implementer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
			close(entered)
			<-ctx.Done()
			return codex.Response{}, ctx.Err()
		})
		f.e.reset = true
		if err := f.e.start(f.ctx, r); err != nil {
			t.Fatal(err)
		}
		awaitSignal(t, entered)
		f.e.deps.Limits.MaxParallelTasks = 3
		holdCompareArm(f, "t1")
		holdCompareArm(f, "t2")
		f.tick()
		checkCompareStates(t, f, "t1", "t2")
		if len(f.e.touchWaits) != 0 {
			t.Fatal("isolated touches blocked", f.e.touchWaits)
		}
	})
	for _, tc := range []struct {
		name, target string
		slots        int
		starts       bool
	}{
		{"too few slots", "", 1, false},
		{"partial boundary", "t1", 2, false},
		{"whole boundary", "t2", 2, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newCompareFixture(t, "t1", "t2")
			f.e.deps.Limits.MaxParallelTasks = tc.slots
			holdCompareArm(f, "t1")
			holdCompareArm(f, "t2")
			if tc.target != "" {
				if _, err := f.db.SetRunControl(f.ctx, store.RunControl{Mode: store.ControlUntil, Target: f.goalID + "/" + tc.target}, nil); err != nil {
					t.Fatal(err)
				}
			}
			f.tick()
			if tc.starts {
				checkCompareStates(t, f, "t1", "t2")
			} else {
				checkCompareStates(t, f)
			}
		})
	}
}

func TestCompareAdmissionGroups(t *testing.T) {
	t.Parallel()
	a := graph.TaskRef{GoalID: "g", ID: "a", Isolated: true, Pair: "g#1"}
	b := graph.TaskRef{GoalID: "g", ID: "b", Isolated: true, Pair: "g#1"}
	c := graph.TaskRef{GoalID: "g", ID: "c", Isolated: true, Pair: "g#1"}
	for _, tc := range []struct {
		name              string
		ready, candidates []graph.TaskRef
		want              [][]graph.TaskRef
	}{
		{"three arms", []graph.TaskRef{a, b, c}, []graph.TaskRef{a, b, c}, [][]graph.TaskRef{{a, b, c}}},
		{"partial scope", []graph.TaskRef{a, b, c}, []graph.TaskRef{a, b}, nil},
		{"suspended arm is not ready", []graph.TaskRef{b, c}, []graph.TaskRef{a, b, c}, [][]graph.TaskRef{{a}, {b, c}}},
		{"partial scope still continues", []graph.TaskRef{b, c}, []graph.TaskRef{a, b}, [][]graph.TaskRef{{a}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := compareGroups(tc.ready, tc.candidates); !reflect.DeepEqual(got, tc.want) {
				t.Fatal(got, tc.want)
			}
		})
	}
}

func fixedCompareSubmit() codex.Response {
	return response(toolCall("write_file", map[string]any{"path": "t1.txt", "content": "fixed\n"}),
		toolCall("submit", map[string]any{"summary": "Fix finding", "tests_run": []string{"fixture gate"},
			"dispositions": []map[string]any{{"finding": 1, "action": "fixed", "reason": "Fixed behavior"}}}))
}

func TestE2ECompareFixRound(t *testing.T) {
	t.Parallel()
	t.Run("review fix", func(t *testing.T) {
		t.Parallel()
		f := newCompareFixture(t, "t1")
		f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
			if n == 0 {
				return rejectReview(), nil
			}
			return passPacketReview(req), nil
		})
		f.provider.set("t1/arm-a", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
			if n == 0 {
				return writeSubmit("t1.txt", "first\n"), nil
			}
			requireText(t, requestText(req), "# Round 2", "# Findings")
			return fixedCompareSubmit(), nil
		})
		f.done()
		implements := runsAt(f.runs("t1"), "implement")
		if len(implements) != 2 || implements[1].Round != 2 || f.provider.count("t1/arm-a") != 2 {
			t.Fatal("fix did not use arm", implements)
		}
		checkCompareDone(t, f, "t1", f.base, f.base)
	})
	t.Run("gate cap and lone a2", func(t *testing.T) {
		t.Parallel()
		f := newCompareFixture(t, "t1", "t2")
		main := f.commit(map[string]string{"main-only.txt": "later main\n"})
		f.moveMain(main)
		g := &compareGate{entered: make(chan struct{}, 4), release: make(chan struct{})}
		f.e.deps.Gate = g
		f.e.deps.Limits.MaxAttempts = 2
		f.e.deps.Limits.MaxFixRounds = 2
		holdCompareArm(f, "t2")
		f.tick()
		awaitSignal(t, g.entered)
		close(g.release)
		f.until(func() bool { return f.task("t1").Status == graph.Blocked })
		gates := runsAt(f.runs("t1"), "gate")
		if task := f.task("t1"); task.Attempt != 2 || task.BlockedReason != string(graph.GateFailed) || len(gates) != 4 || gates[3].Attempt != 2 || gates[3].Round != 2 {
			t.Fatal(task, gates)
		}
		if f.task("t2").Attempt != 1 || f.task("t2").Status != graph.Running {
			t.Fatal("a2 waited on or restarted mate")
		}
		if len(runsAt(f.runs("t1"), "review")) != 0 || len(runsAt(f.runs("t1"), "merge")) != 0 {
			t.Fatal("failed gate reached review or merge")
		}
		if len(f.calls("MergeHead")) != 0 || f.publishedHead() != main {
			t.Fatal("inherit synced main")
		}
		prepares := runsAt(f.runs("t1"), "prepare")
		if len(prepares) != 2 || !strings.Contains(prepares[1].Result, "inherited") {
			t.Fatal("a2 did not exercise inheritance", prepares)
		}
		checkCompareImplements(t, f)
	})
}

type compareGate struct {
	entered chan struct{}
	release chan struct{}
}

func (g *compareGate) Run(ctx context.Context, _ string, _ [][]string, _ gate.Options) (gate.Report, error) {
	g.entered <- struct{}{}
	select {
	case <-g.release:
		return gate.Report{Passed: false}, nil
	case <-ctx.Done():
		return gate.Report{}, ctx.Err()
	}
}

func restartCompare(t *testing.T, f *fixture) *attemptState {
	f.cancel()
	f.waitJobs()
	f.ctx, f.cancel = context.WithCancel(context.Background())
	t.Cleanup(f.cancel)
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	a := f.e.continued[taskKey{f.goalID, "t1"}]
	if a == nil || a.compare == nil || a.compare.Base != f.base || a.compare.Role.Model != "arm-a" {
		t.Fatalf("restart lost compare: %+v logs=%s", a, f.log.String())
	}
	return a
}

func stopCompareAt(t *testing.T, f *fixture, cut string) {
	entered := make(chan struct{})
	if cut != "pass saved" {
		model, result := "reviewer", passReview()
		if cut == "implement open" {
			model, result = "arm-a", writeSubmit("t1.txt", "after restart\n")
		}
		f.provider.set("t1/"+model, func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
			if n == 0 {
				close(entered)
				<-ctx.Done()
				return codex.Response{}, ctx.Err()
			}
			return result, nil
		})
	}
	f.tick()
	if cut == "pass saved" {
		f.waitJobs()
		reviews := runsAt(f.runs("t1"), "review")
		if len(reviews) != 1 || reviews[0].Status != "succeeded" {
			t.Fatal("PASS cutpoint not reached", reviews)
		}
	} else {
		awaitSignal(t, entered)
	}
	if f.task("t1").Status != graph.Running {
		t.Fatal("collected before restart")
	}
}

func checkCompareImplements(t *testing.T, f *fixture) {
	for _, run := range runsAt(f.runs("t1"), "implement") {
		if !reflect.DeepEqual(modelsForRun(t, f, run.ID), []string{"arm-a"}) || run.BaseCommit != f.base {
			t.Fatal("implement lost pin", run)
		}
	}
}

func checkCompareRestartRuns(t *testing.T, f *fixture, cut string) {
	if len(f.calls("MergeHead")) != 0 {
		t.Fatal("restart merged main")
	}
	if f.task("t1").Attempt != 1 || len(runsAt(f.runs("t1"), "prepare")) != 1 {
		t.Fatal("restart consumed attempt")
	}
	if cut != "implement open" {
		reviews := runsAt(f.runs("t1"), "review")
		if len(reviews) != 2 || reviews[1].Status != "succeeded" || reviews[1].CandidateCommit != reviews[0].CandidateCommit {
			t.Fatal("review not repeated on pinned candidate", reviews)
		}
		return
	}
	implements := runsAt(f.runs("t1"), "implement")
	if len(implements) != 2 {
		t.Fatal("implement not continued", implements)
	}
	checkCompareImplements(t, f)
	events, err := f.db.Events(f.ctx, implements[1].ID)
	if err != nil {
		t.Fatal(err)
	}
	note := readHeadSync(events)
	if note == nil || note.Outcome != "same" || note.To != f.base {
		t.Fatal("opening implement sync lost pin", note)
	}
}

func TestE2ECompareRestartKeepsPin(t *testing.T) {
	t.Parallel()
	for _, cut := range []string{"review open", "pass saved", "implement open"} {
		t.Run(cut, func(t *testing.T) {
			t.Parallel()
			f := newCompareFixture(t, "t1")
			main := f.commit(map[string]string{"main-only.txt": "not arm input\n"})
			f.moveMain(main)
			stopCompareAt(t, f, cut)
			a := restartCompare(t, f)
			if cut != "implement open" {
				if err := f.e.syncOpeningImplement(f.ctx, a); err != nil {
					t.Fatal(err)
				}
				if a.base != f.base || a.headNote == nil || a.headNote.Outcome != "same" {
					t.Fatal("restart imported main", a)
				}
			}
			f.done()
			checkCompareRestartRuns(t, f, cut)
			checkCompareDone(t, f, "t1", f.base, main)
		})
	}
}

func TestE2ECompareReviewerFollowsSettings(t *testing.T) {
	t.Parallel()
	f := newCompareFixture(t, "t1")
	entered, release := make(chan struct{}), make(chan struct{})
	f.provider.set("t1/reviewer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		close(entered)
		select {
		case <-release:
			return rejectReview(), nil
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	f.provider.set("t1/reviewer-b", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		return passPacketReview(req), nil
	})
	f.provider.set("t1/arm-a", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("t1.txt", "first\n"), nil
		}
		return fixedCompareSubmit(), nil
	})
	f.tick()
	awaitSignal(t, entered)
	s := f.e.settings()
	s.Roles.Reviewer.Model = "reviewer-b"
	s.Roles.Implementer.Model = "configured-b"
	useSettings(f, s)
	f.tick()
	close(release)
	f.done()
	reviews := runsAt(f.runs("t1"), "review")
	if len(reviews) != 2 || !reflect.DeepEqual(modelsForRun(t, f, reviews[0].ID), []string{"reviewer"}) || !reflect.DeepEqual(modelsForRun(t, f, reviews[1].ID), []string{"reviewer-b"}) {
		t.Fatal("review reload not applied", reviews)
	}
	for _, run := range runsAt(f.runs("t1"), "implement") {
		if !reflect.DeepEqual(modelsForRun(t, f, run.ID), []string{"arm-a"}) {
			t.Fatal("arm followed settings", run)
		}
	}
	checkCompareDone(t, f, "t1", f.base, f.base)
}

func TestCompareMetadataRejected(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"{", "null", "{}", `{"pair":1,"base":"bad","role":{"Provider":"codex","Model":"arm-a"}}`} {
		t.Run(text, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"t1.txt"}, Compare: text}}, nil)
			f.e.deps.Limits.MaxAttempts = 1
			f.until(func() bool { return f.task("t1").Status == graph.Blocked })
			runs := taskAttemptRuns(f.runs("t1"))
			if f.task("t1").BlockedReason != string(graph.InternalError) || len(runs) != 1 || runs[0].Stage != "prepare" || runs[0].Failure != graph.InternalError || !strings.Contains(runs[0].Result, "compare") {
				t.Fatal("invalid compare not recorded", runs)
			}
			if f.provider.count("t1/implementer") != 0 || f.provider.count("t1/reviewer") != 0 {
				t.Fatal("invalid compare reached provider")
			}
		})
	}
}
