package engine

import (
	"context"
	"encoding/json"
	"github.com/almightie0214/igor-theora/core/codex"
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

func caseRunStateWriteFailureDoesNotStopAdmission(t *testing.T) {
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

func caseRunStateColdDone(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.deps.ColdDone = 123
	f.e = New(f.deps)
	f.done()
	if state := readState(t, f); state.ColdDone != 123 {
		t.Fatalf("cold start completion lost: %+v", state)
	}
}
