package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func consoleSourceHost(t *testing.T) (*engineHost, string) {
	root, err := engineRoot()
	if err != nil {
		t.Fatal(err)
	}
	source := t.TempDir()
	h := &engineHost{home: filepath.Join(root, ".theora"), revision: func() string { return "ui-head" },
		order: []string{"other", "source"}, states: map[string]hostProjectState{
			"other": {Path: t.TempDir(), Status: "running"}, "source": {Path: source, Status: "running"},
		}}
	if err := writeParentState(parentState{Installed: "installed-head"}); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(executionEndpoint{PID: os.Getpid(), Address: "127.0.0.1:12345"})
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, runtimePath(root, "execution.json"), string(data))
	return h, source
}

func publishConsoleSource(t *testing.T, h *engineHost, key string) {
	h.replace.setSource(key)
	h.stateMu.Lock()
	err := h.writeStateLocked()
	h.stateMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
}

func caseConsoleHostSource(t *testing.T) {
	testHome(t)
	h, source := consoleSourceHost(t)
	project := t.TempDir()
	for _, tc := range []struct {
		name, key string
		ready     bool
	}{
		{"different-ui-project", "source", true},
		{"source-handoff", "other", true},
		{"no-source", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			publishConsoleSource(t, h, tc.key)
			want := source
			if tc.key == "other" {
				want = h.states[tc.key].Path
			}
			calls := 0
			metadata := func(_ context.Context, path string, args ...string) ([]byte, error) {
				calls++
				if !tc.ready || path != want || !reflect.DeepEqual(args, []string{"merge-base", "--is-ancestor", "ui-head", "installed-head"}) {
					t.Error("readiness must use the host's source owner", path, args)
					return nil, errors.New("not a source ancestor")
				}
				return nil, nil
			}
			row, err := consoleEngineFromGit(t.Context(), project, "ui-head", metadata)
			if err != nil || row["next_ready"] != tc.ready || (calls > 0) != tc.ready {
				t.Fatalf("next_ready=%v want=%t metadata calls=%d error=%v", row["next_ready"], tc.ready, calls, err)
			}
			state, err := readEngineState()
			if err != nil {
				t.Fatal(err)
			}
			var got string
			if err := json.Unmarshal(state["source_project"], &got); err != nil || tc.ready && got != want || !tc.ready && got != "" {
				t.Fatal("source ownership observation", got, err)
			}
		})
	}
}

func uiSourceRevision(t *testing.T) {
	testHome(t)
	h, source := consoleSourceHost(t)
	publishConsoleSource(t, h, "source")
	c, f, cancel, result := uiExitFixture(t)
	defer cancel()
	if c.home == source {
		t.Fatal("UI must start outside the source project")
	}
	c.mu.Lock()
	c.engineState = func(ctx context.Context, project string) (consoleRow, error) {
		row, err := consoleEngineFromGit(ctx, project, "ui-head", func(_ context.Context, path string, args ...string) ([]byte, error) {
			if path != source {
				return nil, errors.New("UI project does not contain Theora history")
			}
			return nil, nil
		})
		f.reads <- row
		return row, err
	}
	c.mu.Unlock()
	c.signals.change(c.home, []string{"run.state"})
	alarm := nextUIAlarm(t, f, 15*time.Second)
	<-f.reads
	f.set(15, os.Getpid(), true)
	alarm.fire <- f.now()
	select {
	case next := <-result:
		if next != c.binary {
			t.Fatal(next, c.binary)
		}
	case <-contractContext(t).Done():
		t.Fatal("source-owned installed revision did not replace unrelated-project UI")
	}
	<-f.reads
	t.Log("host source differs from UI context; installed descendant schedules one 15s check and replaces the UI")
}
