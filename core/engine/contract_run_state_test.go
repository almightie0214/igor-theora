package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"testing/synctest"
)

func readState(t *testing.T, f *fixture) runState {
	data, err := os.ReadFile(filepath.Join(f.dir, ".theora", "data", "run.state"))
	if err != nil {
		t.Fatal(err)
	}
	var state runState
	if err := json.Unmarshal(data, &state); err != nil {
		t.Fatal(err)
	}
	return state
}

func caseRunStateShowsAuthPause(t *testing.T) { synctest.Test(t, bubblecaseRunStateShowsAuthPause) }

func bubblecaseRunStateShowsAuthPause(t *testing.T) {

	f := newFixture(t, oneTask(), nil)
	f.deps.Revision = func() string { return f.base }
	f.e = New(f.deps)
	stamp := f.clock.Now()
	setAuthFileTime(t, "codex", stamp)
	f.provider.set("T-1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return codex.Response{}, &codex.ErrProviderRejected{Status: 401, Body: "Login required"}
		}
		return writeSubmit("t1.txt", "authenticated\n"), nil
	})
	f.until(func() bool { return f.provider.count("T-1/implementer") == 1 && len(f.e.active) == 0 })
	state := readState(t, f)
	if state.BinaryRevision != f.base || state.AuthPaused == nil || state.AuthPaused.Provider != "codex" || !state.AuthPaused.Since.Equal(stamp) {
		t.Fatalf("pause: %+v", state)
	}
	f.clock.advance(time.Hour)
	f.tick()
	if !readState(t, f).AuthPaused.Since.Equal(stamp) {
		t.Fatal("pause since changed")
	}
	setAuthFileTime(t, "codex", stamp.Add(time.Hour))
	f.done()
	if readState(t, f).AuthPaused != nil {
		t.Fatal("auth pause not cleared to null")
	}
	data, err := os.ReadFile(filepath.Join(f.dir, ".theora", "data", "run.state"))
	if err != nil {
		t.Fatal(err)
	}
	var value map[string]json.RawMessage
	if err := json.Unmarshal(data, &value); err != nil || string(value["auth_paused"]) != "null" {
		t.Fatalf("state: %s %v", data, err)
	}
}

func caseRunStateWriteFailureDoesNotStopAdmission(t *testing.T) {
	synctest.Test(t, bubblecaseRunStateWriteFailureDoesNotStopAdmission)
}

func bubblecaseRunStateWriteFailureDoesNotStopAdmission(t *testing.T) {

	f := newFixture(t, oneTask(), nil)
	if err := os.Mkdir(filepath.Join(f.dir, ".theora", "data", "run.state"), 0700); err != nil {
		t.Fatal(err)
	}
	f.done()
	if f.task("T-1").Status != "done" {
		t.Fatal("observation failure blocked execution")
	}
}

type testSwitch struct {
	enabled bool
	pending bool
	heads   []string
}

func (s *testSwitch) BuildEnabled() bool { return s.enabled }
func (s *testSwitch) Pending() bool      { return s.pending }
func (s *testSwitch) Ready(head string) {
	s.heads = append(s.heads, head)
	s.pending = true
}

func caseRebuildHostSource(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		name := "other"
		if enabled {
			name = "source"
		}
		t.Run(name, parallelFixtureBubble(func(t *testing.T) {

			f := newFixture(t, oneTask(), nil)
			enableBuild(f)
			s := &testSwitch{enabled: enabled}
			f.e.deps.Switch = s
			f.e.startAfter = f.clock.Now().Add(time.Hour)
			if err := os.WriteFile(f.deps.BinaryPath+".new", []byte("previous candidate"), 0700); err != nil {
				t.Fatal(err)
			}
			commitBuildFile(f, "core/change.go", "host build\n")
			f.tick()
			if !enabled {
				body, err := os.ReadFile(f.deps.BinaryPath + ".new")
				if err != nil || string(body) != "previous candidate" || f.e.building != nil || len(s.heads) != 0 {
					t.Fatalf("non-source changed installation: %q %v", body, err)
				}
				s.pending = true
				f.e.startAfter = time.Time{}
				f.tick()
				checkPendingImplementation(t, f)
				return
			}
			awaitBuild(f, f.e.building)
			f.tick()
			if len(s.heads) != 1 || s.heads[0] != f.e.buildHead || !s.Pending() {
				t.Fatalf("host did not receive ready head: %+v", s)
			}
			f.e.startAfter = time.Time{}
			f.clock.advance(4 * time.Minute)
			f.tick()
			checkPendingImplementation(t, f)
			if len(s.heads) != 1 || f.e.switching != nil {
				t.Fatal("source did not leave the host in charge while implementing")
			}
		}))
	}
	t.Run("ended engines", caseRebuildHostClosed)
}

func checkPendingImplementation(t *testing.T, f *fixture) {
	awaitHeld(f, "T-1", "implement")
	if len(runsAt(f.runs("T-1"), "prepare")) != 1 || len(runsAt(f.runs("T-1"), "capture")) != 0 {
		t.Fatal("did not prepare and hold implementation", f.runs("T-1"))
	}
}

func caseRebuildHostClosed(t *testing.T) {
	for _, stopped := range []bool{false, true} {
		name := "stopping"
		if stopped {
			name = "stopped"
		}
		t.Run(name, parallelFixtureBubble(func(t *testing.T) {

			f := newFixture(t, oneTask(), nil)
			enableBuild(f)
			f.e.deps.Switch = &testSwitch{enabled: true, pending: true}
			if err := f.e.initRebuild(f.ctx); err != nil {
				t.Fatal(err)
			}
			f.e.LockSwitch()
			f.e.CancelSwitch()
			f.e.UnlockSwitch()
			if stopped {
				if err := f.e.Leave(f.ctx); err != nil {
					t.Fatal(err)
				}
			}
			commitBuildFile(f, "core/change.go", "changed after shutdown\n")
			if err := os.WriteFile(f.deps.BinaryPath+".new", []byte("accepted candidate"), 0700); err != nil {
				t.Fatal(err)
			}
			f.e.LockSwitch()
			safe, err := f.e.CanSwitch(f.ctx)
			job := f.e.building
			f.e.UnlockSwitch()
			if job != nil {
				awaitBuild(f, job)
			}
			body, readErr := os.ReadFile(f.deps.BinaryPath + ".new")
			if err != nil || safe || readErr != nil || string(body) != "accepted candidate" {
				t.Fatalf("ended engine changed build ownership: safe=%t error=%v candidate=%q read=%v", safe, err, body, readErr)
			}
		}))
	}
}

func caseRebuildHostSafety(t *testing.T) { t.Parallel(); synctest.Test(t, bubblecaseRebuildHostSafety) }

func bubblecaseRebuildHostSafety(t *testing.T) {

	f := newFixture(t, []graph.Task{{ID: "T-1", Touches: []string{"t1.txt"}}, {ID: "T-2", Touches: []string{"t2.txt"}}}, nil)
	s := &testSwitch{}
	f.deps.Switch = s
	f.e = New(f.deps)
	reviewEntered, reviewFinish := holdReviewer(f, "T-1")
	entered := make(chan context.Context)
	f.provider.set("T-2/implementer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		if n > 0 {
			requireText(t, requestText(req), "# Goal")
			return writeSubmit("t2.txt", "continued\n"), nil
		}
		entered <- ctx
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	f.tick()
	requestCtx := awaitSignal(t, f.waitCtx, entered)
	awaitSignal(t, f.waitCtx, reviewEntered)
	s.pending = true
	f.e.LockSwitch()
	safe, err := f.e.CanSwitch(f.ctx)
	f.e.UnlockSwitch()
	if err != nil || safe || requestCtx.Err() != nil {
		t.Fatalf("unsafe switch cancelled work: safe=%t error=%v request=%v", safe, err, requestCtx.Err())
	}
	close(reviewFinish)
	f.until(func() bool {
		j := f.e.active[taskKey{"G-1", "T-1"}]
		if j == nil {
			return false
		}
		j.mu.Lock()
		defer j.mu.Unlock()
		return j.held && j.last.stage == "merge"
	})
	f.e.LockSwitch()
	safe, err = f.e.CanSwitch(f.ctx)
	if err == nil && safe {
		f.e.CancelSwitch()
	}
	f.e.UnlockSwitch()
	if err != nil || !safe || requestCtx.Err() == nil {
		t.Fatalf("safe switch did not cancel work: safe=%t error=%v request=%v", safe, err, requestCtx.Err())
	}
	awaitAttempt(f, f.e.active[taskKey{"G-1", "T-1"}])
	awaitAttempt(f, f.e.active[taskKey{"G-1", "T-2"}])
	f.tick() // The completion wake can run before the host calls Leave.
	if task := f.task("T-2"); task.Status != graph.Running {
		t.Fatal("switch completion became an ordinary failure", task)
	}
	if err := f.e.Leave(f.ctx); err != nil {
		t.Fatal(err)
	}
	if run := runsAt(f.runs("T-2"), "implement")[0]; run.Status != "interrupted" || f.task("T-2").Status != graph.Running {
		t.Fatalf("switch did not retain attempt: %+v, %+v", run, f.task("T-2"))
	}
	s.pending = false
	continueAfterSwitch(t, f)
}

func continueAfterSwitch(t *testing.T, f *fixture) {
	f.e = New(f.deps)
	f.done()
	if f.task("T-2").Attempt != 1 || len(runsAt(f.runs("T-2"), "prepare")) != 1 {
		t.Fatal("switch restarted preparation instead of continuing", f.runs("T-2"))
	}
	implement := runsAt(f.runs("T-2"), "implement")
	if len(implement) != 2 || implement[1].Round != implement[0].Round || implement[1].Worktree != implement[0].Worktree {
		t.Fatal("switch changed round or worktree", implement)
	}
}

func caseRunState(t *testing.T) {
	t.Run("ColdDone", caseRunStateColdDone)
	t.Run("Changes", caseRunStateChanges)
	t.Run("Failures", caseRunStateFailures)
}

func caseRunStateColdDone(t *testing.T) { synctest.Test(t, bubblecaseRunStateColdDone) }

func bubblecaseRunStateColdDone(t *testing.T) {

	f := newFixture(t, oneTask(), nil)
	f.deps.ColdDone = 123
	f.e = New(f.deps)
	f.done()
	if state := readState(t, f); state.ColdDone != 123 {
		t.Fatalf("cold start completion lost: %+v", state)
	}
}

func caseRunStateChanges(t *testing.T) { t.Parallel(); synctest.Test(t, bubblecaseRunStateChanges) }

func bubblecaseRunStateChanges(t *testing.T) {

	f := newFixture(t, oneTask(), nil)
	path := filepath.Join(f.dir, ".theora", "data", "run.state")
	var notices int
	f.e.deps.StateChanged = func() { notices++ }

	f.e.stateAuth(false, "")
	first, err := os.Stat(path)
	if err != nil || notices != 1 || readState(t, f).PushFailed != nil {
		t.Fatalf("initial state: notices=%d stat=%v", notices, err)
	}
	f.e.stateAuth(false, "")
	same, err := os.Stat(path)
	if err != nil || !os.SameFile(first, same) || notices != 1 {
		t.Fatalf("same state replaced or notified: notices=%d stat=%v", notices, err)
	}

	f.e.statePush(true)
	changed, err := os.Stat(path)
	state := readState(t, f)
	if err != nil || os.SameFile(same, changed) || notices != 2 || state.PushFailed == nil || state.PushFailed.Count != 1 {
		t.Fatalf("changed state not published: state=%+v notices=%d stat=%v", state, notices, err)
	}
	checkRunStateExternal(t, f, path, &notices)
}

func checkRunStateExternal(t *testing.T, f *fixture, path string, notices *int) {
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// Another writer may change fields or leave equivalent JSON with different bytes.
	for i, data := range [][]byte{[]byte(`{"writer_pid":-1}`), append(append([]byte(nil), want...), '\n')} {
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		f.e.stateAuth(false, "")
		got, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(got, want) || *notices != 3+i {
			t.Fatalf("external edit not corrected: state=%q notices=%d read=%v", got, *notices, err)
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	f.e.stateAuth(false, "")
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, want) || *notices != 5 {
		t.Fatalf("deleted state not recreated: state=%q notices=%d read=%v", got, *notices, err)
	}
}

func caseRunStateFailures(t *testing.T) {
	t.Run("encode", caseRunStateEncodeError)
	t.Run("read", caseRunStateReadError)
	t.Run("write", caseRunStateWriteError)
}

func caseRunStateEncodeError(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseRunStateEncodeError)
}

func bubblecaseRunStateEncodeError(t *testing.T) {

	f := newFixture(t, oneTask(), nil)
	var notices int
	f.e.deps.StateChanged = func() { notices++ }
	if err := f.e.writeRunState(map[string]string{"status": "ready"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(f.dir, ".theora", "data", "run.state")
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.e.writeRunState(make(chan int)); err == nil || !strings.Contains(err.Error(), "encode run.state") {
		t.Fatalf("encoding error hidden: %v", err)
	}
	after, err := os.Stat(path)
	if err != nil || !os.SameFile(before, after) || notices != 1 {
		t.Fatalf("encoding error changed state: notices=%d stat=%v", notices, err)
	}
}

func caseRunStateReadError(t *testing.T) { t.Parallel(); synctest.Test(t, bubblecaseRunStateReadError) }

func bubblecaseRunStateReadError(t *testing.T) {

	f := newFixture(t, oneTask(), nil)
	var notices int
	f.e.deps.StateChanged = func() { notices++ }
	path := filepath.Join(f.dir, ".theora", "data", "run.state")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	_, readErr := os.ReadFile(path)
	var want *os.PathError
	if !errors.As(readErr, &want) {
		t.Fatalf("fixture did not produce a read error: %v", readErr)
	}
	err := f.e.writeRunState(map[string]string{"status": "ready"})
	var got *os.PathError
	if !errors.As(err, &got) || got.Op != want.Op || got.Path != want.Path || !errors.Is(err, want.Err) || notices != 0 {
		t.Fatalf("read error hidden or replaced: got=%v want=%v notices=%d", err, readErr, notices)
	}
}

func caseRunStateWriteError(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseRunStateWriteError)
}

func bubblecaseRunStateWriteError(t *testing.T) {

	f := newFixture(t, oneTask(), nil)
	root := filepath.Join(f.dir, "blocked")
	dir := filepath.Join(root, ".theora", "data")
	if err := os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, []byte("blocking file"), 0600); err != nil {
		t.Fatal(err)
	}
	mkdirErr := os.MkdirAll(dir, 0700)
	var want *os.PathError
	if !errors.As(mkdirErr, &want) {
		t.Fatalf("fixture did not produce a directory write error: %v", mkdirErr)
	}
	f.e.deps.ProjectPath = root
	var notices int
	f.e.deps.StateChanged = func() { notices++ }
	err := f.e.writeRunState(map[string]string{"status": "ready"})
	var got *os.PathError
	if !errors.As(err, &got) || got.Op != want.Op || got.Path != want.Path || !errors.Is(err, want.Err) || notices != 0 {
		t.Fatalf("write error hidden or replaced: got=%v want=%v notices=%d", err, mkdirErr, notices)
	}
	body, err := os.ReadFile(dir)
	if err != nil || string(body) != "blocking file" {
		t.Fatalf("failed write changed the blocking file: %q %v", body, err)
	}
}
