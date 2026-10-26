package engine

import (
	"context"
	"encoding/json"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"os"
	"path/filepath"
	"testing"
	"time"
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

func caseRunStateShowsAuthPause(t *testing.T) {

	f := newFixture(t, oneTask(), nil)
	f.deps.Revision = func() string { return f.base }
	f.e = New(f.deps)
	stamp := f.clock.Now()
	setAuthFileTime(t, "codex", stamp)
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return codex.Response{}, &codex.ErrProviderRejected{Status: 401, Body: "Login required"}
		}
		return writeSubmit("t1.txt", "authenticated\n"), nil
	})
	f.until(func() bool { return f.provider.count("t1/implementer") == 1 && len(f.e.active) == 0 })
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

	f := newFixture(t, oneTask(), nil)
	if err := os.Mkdir(filepath.Join(f.dir, ".theora", "data", "run.state"), 0700); err != nil {
		t.Fatal(err)
	}
	f.done()
	if f.task("t1").Status != "done" {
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
		t.Run(name, func(t *testing.T) {
			t.Parallel()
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
				if len(f.e.active) != 0 {
					t.Fatal("non-source admitted while host switch pending")
				}
				return
			}
			awaitBuild(f, f.e.building)
			f.tick()
			if len(s.heads) != 1 || s.heads[0] != f.e.buildHead || !s.Pending() {
				t.Fatalf("host did not receive ready head: %+v", s)
			}
			f.e.startAfter = time.Time{}
			f.clock.advance(rebuildWaitCap)
			f.tick()
			if len(s.heads) != 1 || f.e.switching != nil || len(f.e.active) != 0 {
				t.Fatal("project owns host switch deadline")
			}
		})
	}
	t.Run("ended engines", caseRebuildHostClosed)
}

func caseRebuildHostClosed(t *testing.T) {
	for _, stopped := range []bool{false, true} {
		name := "stopping"
		if stopped {
			name = "stopped"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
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
			safe, err := f.e.CanSwitch(f.ctx, false)
			job := f.e.building
			f.e.UnlockSwitch()
			if job != nil {
				awaitBuild(f, job)
			}
			body, readErr := os.ReadFile(f.deps.BinaryPath + ".new")
			if err != nil || safe || readErr != nil || string(body) != "accepted candidate" {
				t.Fatalf("ended engine changed build ownership: safe=%t error=%v candidate=%q read=%v", safe, err, body, readErr)
			}
		})
	}
}

func caseRebuildHostSafety(t *testing.T) {
	t.Parallel()
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"t1.txt"}}, {ID: "t2", Touches: []string{"t2.txt"}}}, nil)
	g := waitingGate{make(chan struct{}), make(chan struct{})}
	s := &testSwitch{}
	f.deps.Gate, f.deps.Switch = g, s
	f.e = New(f.deps)
	entered := make(chan context.Context)
	f.provider.set("t2/implementer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		if n > 0 {
			requireText(t, requestText(req), "# Restart")
			return writeSubmit("t2.txt", "continued\n"), nil
		}
		entered <- ctx
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	f.tick()
	requestCtx := awaitSignal(t, f.waitCtx, entered)
	awaitSignal(t, f.waitCtx, g.entered)
	s.pending = true
	f.e.LockSwitch()
	safe, err := f.e.CanSwitch(f.ctx, false)
	f.e.UnlockSwitch()
	if err != nil || safe || requestCtx.Err() != nil {
		t.Fatalf("unsafe switch cancelled work: safe=%t error=%v request=%v", safe, err, requestCtx.Err())
	}
	close(g.finish)
	f.until(func() bool {
		j := f.e.active[taskKey{"g1", "t1"}]
		if j == nil {
			return false
		}
		j.mu.Lock()
		defer j.mu.Unlock()
		return j.held && j.last.stage == "merge"
	})
	f.e.LockSwitch()
	safe, err = f.e.CanSwitch(f.ctx, false)
	if err == nil && safe {
		f.e.CancelSwitch()
	}
	f.e.UnlockSwitch()
	if err != nil || !safe || requestCtx.Err() == nil {
		t.Fatalf("safe switch did not cancel work: safe=%t error=%v request=%v", safe, err, requestCtx.Err())
	}
	awaitAttempt(f, f.e.active[taskKey{"g1", "t1"}])
	awaitAttempt(f, f.e.active[taskKey{"g1", "t2"}])
	f.tick() // The completion wake can run before the host calls Leave.
	if task := f.task("t2"); task.Status != graph.Running {
		t.Fatal("switch completion became an ordinary failure", task)
	}
	if err := f.e.Leave(f.ctx); err != nil {
		t.Fatal(err)
	}
	if run := runsAt(f.runs("t2"), "implement")[0]; run.Status != "interrupted" || f.task("t2").Status != graph.Running {
		t.Fatalf("switch did not retain attempt: %+v, %+v", run, f.task("t2"))
	}
	s.pending = false
	continueAfterSwitch(t, f)
}

func continueAfterSwitch(t *testing.T, f *fixture) {
	f.e = New(f.deps)
	f.done()
	if f.task("t2").Attempt != 1 || len(runsAt(f.runs("t2"), "prepare")) != 1 {
		t.Fatal("switch restarted preparation instead of continuing", f.runs("t2"))
	}
	implement := runsAt(f.runs("t2"), "implement")
	if len(implement) != 2 || implement[1].Round != implement[0].Round || implement[1].Worktree != implement[0].Worktree {
		t.Fatal("switch changed round or worktree", implement)
	}
}

func caseRunStateColdDone(t *testing.T) {

	f := newFixture(t, oneTask(), nil)
	f.deps.ColdDone = 123
	f.e = New(f.deps)
	f.done()
	if state := readState(t, f); state.ColdDone != 123 {
		t.Fatalf("cold start completion lost: %+v", state)
	}
}
