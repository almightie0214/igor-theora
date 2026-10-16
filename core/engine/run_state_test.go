package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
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

func TestRunStateShowsAuthPause(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.deps.Revision = func() string { return f.base }
	f.e = New(f.deps)
	stamp := f.clock.Now()
	setAuthFileTime(t, f.dir, "codex", stamp)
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
	setAuthFileTime(t, f.dir, "codex", stamp.Add(time.Hour))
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

func TestRunStatePushFailureCountsAndClears(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	g := &pushGit{Git: f.git, upstreamErr: errors.New("lookup failed")}
	f.e.deps.Git = g
	f.e.statePush(true)
	stamp := f.clock.Now()
	f.clock.advance(time.Hour)
	f.e.statePush(true)
	state := readState(t, f)
	if state.PushFailed == nil || state.PushFailed.Count != 2 || !state.PushFailed.Since.Equal(stamp) {
		t.Fatalf("push state: %+v", state)
	}
	g.upstreamErr = nil
	g.engine = f.e
	f.e.statePush(false)
	if readState(t, f).PushFailed != nil {
		t.Fatal("successful push did not clear failure")
	}
}

func TestRunStateWriteFailureDoesNotStopAdmission(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	if err := os.Mkdir(filepath.Join(f.dir, ".theora", "data", "run.state"), 0700); err != nil {
		t.Fatal(err)
	}
	f.done()
	if f.task("t1").Status != "done" {
		t.Fatal("observation failure blocked execution")
	}
}

func TestRunStateRestartNullUntilFirstRestart(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.e.stateMu.Lock()
	f.e.writeStateLocked()
	f.e.stateMu.Unlock()
	data, err := os.ReadFile(filepath.Join(f.dir, ".theora", "data", "run.state"))
	var fields map[string]json.RawMessage
	if err != nil || json.Unmarshal(data, &fields) != nil || string(fields["last_restart"]) != "null" {
		t.Fatalf("initial state: %s %v", data, err)
	}
	if state := readState(t, f); state.WriterPID != os.Getpid() {
		t.Fatalf("full write pid: %d; want %d", state.WriterPID, os.Getpid())
	}
	f.e.stateRestart("test restart")
	state := readState(t, f)
	if state.WriterPID != os.Getpid() {
		t.Fatalf("writer pid: %d; want %d", state.WriterPID, os.Getpid())
	}
	if state.LastRestart == nil || state.LastRestart.Reason != "test restart" || !state.LastRestart.At.Equal(f.clock.Now()) {
		t.Fatalf("restart state: %+v", state)
	}
}

func TestRunStateJudgeResetKeepsWriter(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	stamp := f.clock.Now()
	deadline := stamp.Add(3 * time.Minute)
	initial := runState{WriterPID: -1, BinaryRevision: "old-child", JudgeUnauthorized: &stamp,
		Rebuild: &rebuildState{Stage: "ready", Head: "old-head", At: stamp, Deadline: &deadline}}
	if err := writeRunState(f.dir, initial); err != nil {
		t.Fatal(err)
	}
	f.e.stateJudgeReset()
	state := readState(t, f)
	if state.JudgeUnauthorized != nil || state.WriterPID != initial.WriterPID || state.BinaryRevision != initial.BinaryRevision {
		t.Fatalf("reset changed child observations: %+v", state)
	}
	if state.Rebuild == nil || state.Rebuild.Stage != "ready" || state.Rebuild.Head != "old-head" || !state.Rebuild.At.Equal(stamp) || state.Rebuild.Deadline == nil || !state.Rebuild.Deadline.Equal(deadline) {
		t.Fatalf("reset changed build observation: %+v", state.Rebuild)
	}
	// The first full write by a new child replaces the old observation entirely.
	if err := f.e.initRebuild(f.ctx); err != nil {
		t.Fatal(err)
	}
	state = readState(t, f)
	if state.WriterPID != os.Getpid() || state.Rebuild != nil || state.BinaryRevision == "old-child" {
		t.Fatalf("new child state: %+v", state)
	}
}

func TestMaestroOnceKeepsChildObservations(t *testing.T) {
	t.Parallel()
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprint(fail), func(t *testing.T) {
			f := newFixture(t, oneTask(), nil)
			f.deps.Revision = func() string { return "parent-revision" }
			initial := runState{BinaryRevision: "child-revision", AuthPaused: &authState{"xai", f.clock.Now()}, PushFailed: &pushState{f.clock.Now(), 2}}
			f.deps.ObservedState, _ = json.Marshal(initial)
			f.deps.ParentState = json.RawMessage(`{"restarts":3}`)
			f.provider.set("t1/maestro", func(context.Context, codex.Request, int) (codex.Response, error) {
				if fail {
					return codex.Response{}, codex.ErrProviderUnavailable
				}
				return response(toolCall("restart", map[string]any{})), nil
			})
			err := MaestroOnce(f.ctx, f.deps, Trigger{Task: ref(f.task("t1"))})
			var decision *ErrMaestroResult
			if fail == errors.As(err, &decision) {
				t.Fatalf("wrong decision: %v", err)
			}
			state := readState(t, f)
			if state.BinaryRevision != "child-revision" || state.AuthPaused == nil || state.AuthPaused.Provider != "xai" || state.PushFailed == nil || state.PushFailed.Count != 2 || string(state.Parent) != string(f.deps.ParentState) {
				t.Fatalf("lost observations: %+v", state)
			}
			if fail != (state.LastRestart != nil) {
				t.Fatalf("wrong restart observation: %+v", state)
			}
		})
	}
}
