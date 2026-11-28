package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestLanes(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"Validation", checkLaneValidation},
		{"Submit", checkLaneTerminals},
		{"FailureKeepsAttempt", checkLaneRestart},
		{"CancelAndNoLimit", checkLaneCancel},
		{"CancelAll", checkLaneCancelAll},
		{"RecordFailure", checkLaneRecordFailure},
		{"StartAndNoteFailure", checkLaneStartFailure},
		{"Reset", checkLaneReset},
		{"Published", checkLanePublished},
		{"ExecutionReferences", checkLaneExecutionReferences},
		{"JoinedExecutionReferences", checkJoinedCheckReferences},
	} {
		t.Run(test.name, test.check)
	}
}

func laneAttempt(t *testing.T, f *fixture) *attemptState {
	f.transition("T-1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
	a := f.e.newAttempt(f.task("T-1"), nil)
	if err := f.e.stage(f.ctx, a, "prepare", func() error { return f.e.prepare(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.cancel(); closeLanes(a) })
	return a
}

func laneInputs() []agent.Lane {
	return []agent.Lane{{Paths: []string{"left.txt"}, Brief: "Edit left; run package tests"}, {Paths: []string{"right.txt"}, Brief: "Edit right; run package tests"}}
}

func laneRows(t *testing.T, f *fixture, parent int64) []store.Run {
	runs, err := f.db.LaneRuns(f.waitCtx, parent)
	if err != nil {
		t.Fatal(err)
	}
	return runs
}

func checkLaneValidation(t *testing.T) {
	tests := []struct {
		name  string
		lanes []agent.Lane
	}{
		{"zero", nil},
		{"five", append(laneInputs(), laneInputs()...)},
		{"empty paths", []agent.Lane{{Brief: "brief"}}},
		{"17 paths", []agent.Lane{{Paths: strings.Split(strings.Repeat("left.txt,", 16)+"right.txt", ","), Brief: "brief"}}},
		{"long path", []agent.Lane{{Paths: []string{strings.Repeat("a", 201)}, Brief: "brief"}}},
		{"empty brief", []agent.Lane{{Paths: []string{"left.txt"}}}},
		{"long brief", []agent.Lane{{Paths: []string{"left.txt"}, Brief: strings.Repeat("가", 4001)}}},
		{"parent path", []agent.Lane{{Paths: []string{"../x"}, Brief: "brief"}}},
		{"temp", []agent.Lane{{Paths: []string{"{tmp}/x"}, Brief: "brief"}}},
		{"reserved", []agent.Lane{{Paths: []string{".git/x"}, Brief: "brief"}}},
		{"absolute", []agent.Lane{{Paths: []string{"/x"}, Brief: "brief"}}},
		{"overlap", []agent.Lane{{Paths: []string{"left.txt"}, Brief: "brief"}, {Paths: []string{"left.txt/child"}, Brief: "brief"}}},
		{"name prefix overlap", []agent.Lane{{Paths: []string{"left.txt"}, Brief: "brief"}, {Paths: []string{"left.txt.d/child"}, Brief: "brief"}}},
	}
	tests[1].lanes = append(tests[1].lanes, agent.Lane{Paths: []string{"fifth"}, Brief: "brief"})
	for _, test := range tests {
		bubble := func(t *testing.T) {
			f := newFixture(t, []graph.Task{{ID: "T-1", Allowed: []string{"left.txt", "right.txt", "t1.txt"}}}, nil)
			a := laneAttempt(t, f)
			out, err := f.e.delegate(f.ctx, a, test.lanes, f.e.settings())
			if err != nil || !strings.HasPrefix(out, "tool_error:") || len(laneRows(t, f, a.runID)) != 0 {
				t.Fatalf("rejected batch opened runs: %q %v", out, err)
			}
		}
		t.Run(test.name, func(t *testing.T) { synctest.Test(t, bubble) })
	}
	t.Run("active lanes reject another batch", checkLaneValidationActive)
}

func checkLaneValidationActive(t *testing.T) { synctest.Test(t, bubbleCheckLaneValidationActive) }

func bubbleCheckLaneValidationActive(t *testing.T) {
	f := newFixture(t, []graph.Task{{ID: "T-1", Allowed: []string{"left.txt", "right.txt", "t1.txt"}}}, nil)
	a := laneAttempt(t, f)
	started := make(chan struct{}, 2)
	f.provider.set("T-1/implementer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		started <- struct{}{}
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	out, err := f.e.delegate(f.ctx, a, laneInputs(), f.e.settings())
	if err != nil {
		t.Fatal(err)
	}
	requireText(t, out, "## lane 1 (left.txt) run", "## lane 2 (right.txt) run")
	for range 2 {
		awaitSignal(t, f.waitCtx, started)
	}
	out, err = f.e.delegate(f.ctx, a, laneInputs(), f.e.settings())
	if err != nil || !strings.HasPrefix(out, "tool_error:") || len(laneRows(t, f, a.runID)) != 2 {
		t.Fatal(out, err)
	}
	f.cancel()
	closeLanes(a)
}

func checkLaneTerminals(t *testing.T) { t.Parallel(); synctest.Test(t, bubbleCheckLaneTerminals) }

func bubbleCheckLaneTerminals(t *testing.T) {
	f := newFixture(t, []graph.Task{{ID: "T-1", Allowed: []string{"t1.txt"}}}, nil)
	a := laneAttempt(t, f)
	for _, path := range []string{"left.txt", "right.txt"} {
		if err := os.WriteFile(filepath.Join(a.worktree, path), []byte("old\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	started, release := make(chan struct{}, 2), make(chan struct{})
	parentStep := 0
	laneSteps := [2]int{}
	readReady := []chan struct{}{make(chan struct{}), make(chan struct{})}
	f.provider.set("T-1/implementer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
		index := laneRequestIndex(req)
		if index > 0 {
			step := laneSteps[index-1]
			laneSteps[index-1]++
			return laneEdits(t, ctx, req, index, step, started, release, readReady), nil
		}
		step := parentStep
		parentStep++
		switch step {
		case 0:
			return response(toolCall("delegate", map[string]any{"lanes": laneInputs()})), nil
		case 1:
			for range 2 {
				select {
				case <-started:
				case <-ctx.Done():
					t.Error(ctx.Err())
					close(release)
					return codex.Response{}, ctx.Err()
				}
			}
			err := assertOpenLanes(t, f, a)
			close(release)
			if err != nil {
				return codex.Response{}, err
			}
			return response(toolCall("edit_file", map[string]any{"path": "left.txt", "old": "old", "new": "parent"}), toolCall("write_file", map[string]any{"path": "t1.txt", "content": "parent work"}), laneTerminal("submit"), toolCall("write_file", map[string]any{"path": "discarded.txt", "content": "must not run"})), nil
		case 2:
			requireText(t, laneRequestText(req), "tool_denied:", "## lane 1 run", "## lane 2 run", "submitted", "left summary", "right summary")
			return response(toolCall("edit_file", map[string]any{"path": "left.txt", "old": "lane 1", "new": "parent after join"}), laneTerminal("submit")), nil
		default:
			return codex.Response{}, errors.New("unexpected parent request")
		}
	})
	a.conversation = &agent.Conversation{Items: []codex.Item{{Kind: "message", Role: "user", Text: agent.BuildPacket(a.packet)}, {Kind: "message", Role: "assistant", Text: "parent history"}}}
	a.feedback = "# Restart\nparent direction"
	parent := a.runID
	err := f.e.implement(f.ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	if parentStep != 3 {
		t.Fatal("terminal did not pause for join", parentStep)
	}
	data, readErr := os.ReadFile(filepath.Join(a.worktree, "left.txt"))
	if readErr != nil || !strings.Contains(string(data), "parent after join") {
		t.Fatal(string(data), readErr)
	}
	if _, err := os.Stat(filepath.Join(a.worktree, "discarded.txt")); !os.IsNotExist(err) {
		t.Fatal("trailing call executed", err)
	}
	for _, run := range laneRows(t, f, parent) {
		if run.Status != "succeeded" || runUsage(t, f, run.ID).Input == 0 {
			t.Fatal(run)
		}
		assertLaneRequest(t, f, run)
		if _, err := f.db.RunToolOutput(f.ctx, run.ID, "gate-1-1"); err == nil {
			t.Fatal("lane read gate output")
		}
	}
}

func laneRequestIndex(req codex.Request) int {
	for i := 1; i <= 2; i++ {
		if strings.Contains(req.Items[0].Text, fmt.Sprintf("\n# Lane %d/", i)) {
			return i
		}
	}
	return 0
}

func laneTerminal(name string) codex.Item {
	return toolCall(name, map[string]any{"summary": "Parent complete", "tests_run": []string{}})
}

func laneEdits(t *testing.T, ctx context.Context, req codex.Request, index, step int, started chan<- struct{}, release <-chan struct{}, readReady []chan struct{}) codex.Response {
	path := []string{"left.txt", "right.txt"}[index-1]
	switch step {
	case 0:
		started <- struct{}{}
		select {
		case <-release:
		case <-ctx.Done():
			return codex.Response{}
		}
		other := []string{"right.txt", "left.txt"}[index-1]
		return response(toolCall("ask_reviewer", map[string]any{"question": "not allowed"}), toolCall("write_file", map[string]any{"path": "t1.txt", "content": "not owned"}), toolCall("write_file", map[string]any{"path": other, "content": "intrusion"}))
	case 1:
		denials := 0
		for _, item := range req.Items {
			if item.Name == "write_file" && strings.Contains(item.Output, "tool_denied:") {
				denials++
			}
		}
		if denials != 2 {
			t.Errorf("lane writes outside its paths: got %d denials", denials)
		}
		read := toolCall("read_file", map[string]any{"path": path})
		read.CallID = "C"
		return response(toolCall("edit_file", map[string]any{"path": path, "old": "old", "new": fmt.Sprintf("lane %d", index)}), read)
	case 2:
		close(readReady[index-1])
		select {
		case <-readReady[2-index]:
		case <-ctx.Done():
			return codex.Response{}
		}
		return response(toolCall("read_output", map[string]any{"call_id": "C"}))
	case 3:
		last := req.Items[len(req.Items)-1].Output
		requireText(t, last, path, fmt.Sprintf("lane %d", index))
		if strings.Contains(last, fmt.Sprintf("lane %d", 3-index)) {
			t.Error("read_output crossed lane", last)
		}
		return response(toolCall("submit", map[string]any{"summary": "large\n" + strings.Repeat("x", 1995), "tests_run": []string{}}))
	default:
		requireText(t, laneRequestText(req), "submit rejected:")
		return response(toolCall("submit", map[string]any{"summary": strings.TrimSuffix(path, ".txt") + " summary", "tests_run": []string{}}))
	}
}

func assertOpenLanes(t *testing.T, f *fixture, a *attemptState) error {
	rows, err := f.db.LaneRuns(f.waitCtx, a.runID)
	if err != nil || len(rows) != 2 {
		err := fmt.Errorf("lane runs: %+v %v", rows, err)
		t.Error(err)
		return err
	}
	for i, run := range rows {
		if err := assertLaneIdentity(t, run, a); err != nil {
			return err
		}
		events, err := f.db.Events(f.ctx, run.ID)
		if err != nil || len(events) == 0 || events[0].Kind != "note" {
			err := fmt.Errorf("lane events: %+v %v", events, err)
			t.Error(err)
			return err
		}
		requireText(t, events[0].Payload, `"parent":`, `"index":`, `"paths":`, `"goal":"G-1"`, `"task":"T-1"`, laneInputs()[i].Paths[0])
	}
	return assertParentRuns(t, f, a)
}

func assertParentRuns(t *testing.T, f *fixture, a *attemptState) error {
	runs, err := f.db.OpenRuns(f.ctx, ref(a.task))
	if err != nil || len(runs) != 1 || runs[0].ID != a.runID {
		err := fmt.Errorf("open runs: %+v %v", runs, err)
		t.Error(err)
		return err
	}
	runs, err = f.db.Runs(f.ctx, ref(a.task), nil)
	if err != nil {
		t.Error(err)
		return err
	}
	for _, run := range runs {
		if run.ParentRun != 0 {
			err := fmt.Errorf("lane in parent runs: %+v", run)
			t.Error(err)
			return err
		}
	}
	latest, err := f.db.LatestTaskRuns(f.ctx)
	if err != nil || len(latest) != 1 || latest[0].ID != a.runID {
		err := fmt.Errorf("lane in execution list: %+v %v", latest, err)
		t.Error(err)
		return err
	}
	return nil
}

func assertLaneIdentity(t *testing.T, run store.Run, a *attemptState) error {
	if run.ParentRun != a.runID || run.GoalID != store.LanesGoal || run.TaskID != store.LanesTask || run.Stage != "implement" || run.Status != "running" || run.Attempt != a.task.Attempt || run.Round != a.round || run.Worktree != a.worktree || run.BaseCommit != a.base {
		err := fmt.Errorf("lane identity: %+v", run)
		t.Error(err)
		return err
	}
	return nil
}

func assertLaneRequest(t *testing.T, f *fixture, run store.Run) {
	events, err := f.db.Events(f.ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	var records []agent.EventRecord
	for _, event := range events {
		records = append(records, agent.EventRecord{Kind: event.Kind, Payload: event.Payload})
	}
	requests, err := agent.AssembleRequests(records)
	if err != nil || len(requests) == 0 {
		t.Fatal(requests, err)
	}
	first := requests[0]
	if len(first.Items) != 1 || !strings.Contains(first.Items[0].Text, "\n# Lane ") {
		t.Fatal("lane inherited prior conversation", first.Items)
	}
	for _, tool := range first.Tools {
		if tool.Name == "delegate" || tool.Name == "ask_reviewer" {
			t.Fatal("lane has parent tool", tool.Name)
		}
	}
	requireText(t, first.CacheKey, "/a1/lane")
}

func checkLaneRestart(t *testing.T) {
	for _, rejected := range []bool{false, true} {
		bubble := func(t *testing.T) {
			f := newFixture(t, oneTask(), nil)
			a := laneAttempt(t, f)
			step := 0
			f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				if laneRequestIndex(req) > 0 {
					if rejected {
						return codex.Response{}, &codex.ErrProviderRejected{Body: "lane authentication rejected"}
					}
					return response(codex.Item{Kind: "message", Role: "assistant", Text: "no tools"}), nil
				}
				step++
				if step == 1 {
					return response(toolCall("delegate", map[string]any{"lanes": laneInputs()})), nil
				}
				if step == 2 {
					return response(laneTerminal("submit")), nil
				}
				kind := "no_progress"
				if rejected {
					kind = "provider_rejected"
				}
				requireText(t, laneRequestText(req), "failed: "+kind)
				return codex.Response{}, codex.ErrProviderUnavailable
			})
			parent := a.runID
			err := f.e.implement(f.ctx, a)
			if failure(err) != graph.ProviderUnavailable {
				t.Fatal("lane failure escaped to attempt", err)
			}
			out := f.e.fail(f.ctx, a, err)
			if out.err != nil {
				t.Fatal(out.err)
			}
			rows := laneRows(t, f, parent)
			if len(rows) != 2 {
				t.Fatal(rows)
			}
			if rejected {
				f.e.providerMu.Lock()
				for _, run := range rows {
					if !f.e.authNotified[run.ID] {
						t.Error("auth observation lost lane id", run.ID)
					}
				}
				f.e.providerMu.Unlock()
			}
			if err := f.e.transition(f.ctx, a.task, out.event); err != nil {
				t.Fatal(err)
			}
			if task := f.task("T-1"); task.Attempt != 1 || task.Status != graph.ReadyStatus {
				t.Fatal("lane failure consumed the attempt or stopped the Task", task)
			}
		}
		t.Run(fmt.Sprint(rejected), func(t *testing.T) { synctest.Test(t, bubble) })
	}
}

func checkLaneCancel(t *testing.T) {
	for _, complete := range []bool{false, true} {
		bubble := func(t *testing.T) {
			f := newFixture(t, oneTask(), nil)
			a := laneAttempt(t, f)
			entered := make(chan struct{})
			cancelled, leave := make(chan struct{}), make(chan struct{})
			parentStep := 0
			f.provider.set("T-1/implementer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
				index := laneRequestIndex(req)
				if index == 1 {
					return writeSubmit("left.txt", "finished first"), nil
				}
				if index == 2 {
					requireNoDeadline(t, f.clock, ctx, "second lane request")
					close(entered)
					select {
					case <-leave:
						return writeSubmit("right.txt", "finished after a long wait"), nil
					case <-ctx.Done():
						close(cancelled)
					}
					select {
					case <-leave:
					case <-f.waitCtx.Done():
					}
					return codex.Response{}, ctx.Err()
				}
				parentStep++
				if parentStep == 1 {
					return response(toolCall("delegate", map[string]any{"lanes": laneInputs()})), nil
				}
				return response(laneTerminal("submit")), nil
			})
			parent := a.runID
			done := make(chan error, 1)
			spec := f.e.agentSpec(f.ctx, a, "implementer")
			joining := make(chan struct{}, 2)
			join := spec.Join
			spec.Join = func(ctx context.Context) (string, error) {
				requireNoDeadline(t, f.clock, ctx, "lane join")
				joining <- struct{}{}
				return join(ctx)
			}
			go func() { _, err := agent.Run(f.ctx, spec); done <- err }()
			awaitSignal(t, f.waitCtx, entered)
			awaitSignal(t, f.waitCtx, joining)
			// First lane has durably finished while join waits for the second.
			awaitSignal(t, f.waitCtx, a.lanes[0].done)
			f.write(filepath.Join(".theora", "outputs", "G-1--T-1--a1", "lane-output"), "kept")
			if complete {
				close(leave)
				if err := awaitSignal(t, f.waitCtx, done); err != nil {
					t.Fatal("long lane join prevented submit", err)
				}
				rows := laneRows(t, f, parent)
				if len(rows) != 2 || rows[0].Status != "succeeded" || rows[1].Status != "succeeded" {
					t.Fatal("long-running lane did not complete", rows)
				}
				return
			}
			f.cancel()
			awaitSignal(t, f.waitCtx, cancelled)
			assertLaneClosing(t, f, a, parent)
			close(leave)
			err := awaitSignal(t, f.waitCtx, done)
			if failure(err) != graph.Interrupted {
				t.Fatal(err)
			}
			assertLaneCancelled(t, f, a, parent, err)
		}
		t.Run(fmt.Sprint(complete), func(t *testing.T) { synctest.Test(t, bubble) })
	}
}

func assertLaneCancelled(t *testing.T, f *fixture, a *attemptState, parent int64, err error) {
	rows := laneRows(t, f, parent)
	if len(rows) != 2 || rows[0].Status != "succeeded" || rows[1].Status != "interrupted" {
		t.Fatal(rows)
	}
	notice, joinErr := joinLanes(f.waitCtx, a)
	if joinErr != nil {
		t.Fatal(joinErr)
	}
	requireText(t, notice, "submitted", "Implement task", "failed: interrupted")
	if _, err := os.Stat(f.e.runTemp(parent, "implementer")); !os.IsNotExist(err) {
		t.Fatal("parent temp removed before lane join or left behind", err)
	}
	if _, err := os.Stat(filepath.Join(f.e.attemptOutputs(a.task, 1), "lane-output")); err != nil {
		t.Fatal("stop deleted attempt output", err)
	}
	out := f.e.fail(f.waitCtx, a, err)
	if out.err != nil {
		t.Fatal(out.err)
	}
	if err := f.e.stoppedResult(f.waitCtx, &job{task: a.task, userStop: true}, &out); err != nil || out.event.Kind != graph.UserStopped {
		t.Fatal(out, err)
	}
}

func checkLaneRecordFailure(t *testing.T) {
	for _, ending := range []string{"submit", "provider", "stop"} {
		bubble := func(t *testing.T) {
			f := newFixture(t, oneTask(), nil)
			a := laneAttempt(t, f)
			scopeSQL(t, f, `CREATE TRIGGER deny_lane_finish BEFORE UPDATE OF status ON runs WHEN OLD.parent_run IS NOT NULL BEGIN SELECT RAISE(FAIL,'lane finish denied'); END`)
			step := 0
			f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				if laneRequestIndex(req) > 0 {
					return writeSubmit("left.txt", "lane work"), nil
				}
				step++
				switch step {
				case 1:
					return response(toolCall("delegate", map[string]any{"lanes": laneInputs()[:1]})), nil
				case 2:
					return response(laneTerminal("submit")), nil
				default:
					if ending == "provider" {
						return codex.Response{}, codex.ErrProviderUnavailable
					}
					if ending == "stop" {
						f.cancel()
						return codex.Response{}, context.Canceled
					}
					return response(laneTerminal("submit")), nil
				}
			})
			parent := a.runID
			err := f.e.implement(f.ctx, a)
			if failure(err) != graph.InternalError {
				t.Fatal(err)
			}
			requireText(t, err.Error(), "lane finish denied")
			if ending == "provider" {
				requireText(t, err.Error(), codex.ErrProviderUnavailable.Error())
			}
			if ending == "stop" {
				err = &agent.RunError{Failure: string(graph.Interrupted), Cause: context.Canceled}
				out := f.e.fail(f.waitCtx, a, err)
				if out.err != nil {
					t.Fatal(out.err)
				}
				assertLaneRecordFailure(t, f, a, parent, ending, out)
				return
			}
			designOK(t, f.e.abortConflict(f.waitCtx, a))
			patch, perr := f.e.salvage(f.waitCtx, a)
			designOK(t, perr)
			designOK(t, f.e.closeStage(f.waitCtx, a, err, patch))
			assertLaneRecordFailure(t, f, a, parent, ending, outcome{})
		}
		t.Run(ending, func(t *testing.T) { synctest.Test(t, bubble) })
	}
}

func assertLaneRecordFailure(t *testing.T, f *fixture, a *attemptState, parent int64, ending string, out outcome) {
	runs := runsAt(f.runs("T-1"), "implement")
	if len(runs) != 1 || runs[0].ID != parent || runs[0].Status == "running" {
		t.Fatal(runs)
	}
	if ending != "stop" {
		if runs[0].Failure != graph.InternalError {
			t.Fatal(runs, out)
		}
		requireText(t, runs[0].Result, "lane finish denied", "salvage_patch")
	} else {
		err := f.e.stoppedResult(f.waitCtx, &job{task: a.task, userStop: true}, &out)
		if err == nil || out.event.Kind == graph.UserStopped {
			t.Fatal("paused with open lane", out, err)
		}
	}
	open, err := f.db.OpenLaneRuns(f.waitCtx, []int64{parent})
	if err != nil || len(open) != 1 {
		t.Fatal(open, err)
	}
	scopeSQL(t, f, "DROP TRIGGER deny_lane_finish")
	if err := f.e.resetSideRuns(f.waitCtx); err != nil {
		t.Fatal(err)
	}
	rows := laneRows(t, f, parent)
	if rows[0].Status != "interrupted" {
		t.Fatal(rows)
	}
}

func checkLaneStartFailure(t *testing.T) {
	for _, noteFailure := range []bool{false, true} {
		bubble := func(t *testing.T) {
			f := newFixture(t, oneTask(), nil)
			a := laneAttempt(t, f)
			query := `CREATE TRIGGER deny_second_lane BEFORE INSERT ON runs WHEN NEW.parent_run IS NOT NULL AND EXISTS(SELECT 1 FROM runs WHERE parent_run=NEW.parent_run) BEGIN SELECT RAISE(FAIL,'second lane denied'); END`
			if noteFailure {
				query = `CREATE TRIGGER deny_lane_note BEFORE INSERT ON events WHEN NEW.kind='note' AND EXISTS(SELECT 1 FROM runs WHERE id=NEW.run_id AND parent_run IS NOT NULL) BEGIN SELECT RAISE(FAIL,'lane note denied'); END`
			}
			scopeSQL(t, f, query)
			_, err := f.e.delegate(f.ctx, a, laneInputs(), f.e.settings())
			if !noteFailure {
				if err == nil {
					t.Fatal("partial start succeeded")
				}
				rows := laneRows(t, f, a.runID)
				if len(rows) != 1 || rows[0].Status != "interrupted" || f.provider.requestCount() != 0 {
					t.Fatal(rows)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			notice, err := joinLanes(f.ctx, a)
			if err != nil {
				t.Fatal(err)
			}
			requireText(t, notice, "failed: internal_error")
			for _, run := range laneRows(t, f, a.runID) {
				if run.Status != "failed" || run.Failure != graph.InternalError {
					t.Fatal(run)
				}
				requireText(t, run.Result, `"error":`, "lane note denied")
			}
			if err := laneRecordError(a); err != nil {
				t.Fatal("lane execution failure escaped as a recording failure", err)
			}
		}
		t.Run(fmt.Sprint(noteFailure), func(t *testing.T) { synctest.Test(t, bubble) })
	}
}

func checkLaneReset(t *testing.T) { synctest.Test(t, bubbleCheckLaneReset) }

func bubbleCheckLaneReset(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	a := laneAttempt(t, f)
	parent := a.runID
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.LanesGoal, TaskID: store.LanesTask, ParentRun: parent, Stage: "implement", Attempt: 1, Round: 1, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	rows := laneRows(t, f, parent)
	if len(rows) != 1 || rows[0].ID != id || rows[0].Status != "interrupted" || rows[0].Failure != graph.Interrupted {
		t.Fatal(rows)
	}
}

func laneRequestText(req codex.Request) string {
	var b strings.Builder
	for _, item := range req.Items {
		b.WriteString(item.Text)
		b.WriteString(item.Output)
		b.WriteByte('\n')
	}
	return b.String()
}

func assertLaneClosing(t *testing.T, f *fixture, a *attemptState, parent int64) {
	if _, err := os.Stat(f.e.runTemp(parent, "implementer")); err != nil {
		t.Error("parent temp deleted while lane still active", err)
	}
	runs, err := f.db.OpenRuns(f.waitCtx, ref(a.task))
	if err != nil || len(runs) != 1 {
		t.Error("parent stage closed before lanes", runs, err)
	}
}

func checkLanePublished(t *testing.T) { synctest.Test(t, bubbleCheckLanePublished) }

func bubbleCheckLanePublished(t *testing.T) {
	f := newFixture(t, []graph.Task{{ID: "T-1", Touches: []string{"t1.txt"}, Allowed: []string{"t1.txt"}}}, nil)
	step := 0
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if index := laneRequestIndex(req); index > 0 {
			return writeSubmit([]string{"left.txt", "right.txt"}[index-1], "lane content"), nil
		}
		step++
		if step == 1 {
			return response(toolCall("delegate", map[string]any{"lanes": laneInputs()})), nil
		}
		return writeSubmit("t1.txt", "parent content"), nil
	})
	f.done()
	for _, path := range []string{"left.txt", "right.txt"} {
		if got := f.fileAt(f.head(), path); got != "lane content" {
			t.Fatal(path, got)
		}
	}
	runs := f.runs("T-1")
	for _, stage := range []string{"implement", "capture", "gate", "review", "merge"} {
		if len(runsAt(runs, stage)) != 1 {
			t.Fatal("lane changed stage pipeline", stage, runs)
		}
	}
}

func checkLaneCancelAll(t *testing.T) { synctest.Test(t, bubbleCheckLaneCancelAll) }

func bubbleCheckLaneCancelAll(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	a := laneAttempt(t, f)
	entered := make(chan struct{}, 2)
	step := 0
	f.provider.set("T-1/implementer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
		if laneRequestIndex(req) > 0 {
			entered <- struct{}{}
			<-ctx.Done()
			return codex.Response{}, ctx.Err()
		}
		step++
		if step == 1 {
			return response(toolCall("delegate", map[string]any{"lanes": laneInputs()})), nil
		}
		return response(laneTerminal("submit")), nil
	})
	spec := f.e.agentSpec(f.ctx, a, "implementer")
	joining := make(chan struct{})
	join := spec.Join
	spec.Join = func(ctx context.Context) (string, error) { close(joining); return join(ctx) }
	done := make(chan error, 1)
	go func() { _, err := agent.Run(f.ctx, spec); done <- err }()
	awaitSignal(t, f.waitCtx, joining)
	for range 2 {
		awaitSignal(t, f.waitCtx, entered)
	}
	f.cancel()
	if err := awaitSignal(t, f.waitCtx, done); failure(err) != graph.Interrupted {
		t.Fatal(err)
	}
	for _, run := range laneRows(t, f, a.runID) {
		if run.Status != "interrupted" || run.Failure != graph.Interrupted {
			t.Fatal(run)
		}
	}
}
