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
