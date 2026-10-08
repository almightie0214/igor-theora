package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestStatusRunStateAndParentRevision(t *testing.T) {
	t.Parallel()
	dir := gitProject(t)
	s, err := store.Open(filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	seedTask(t, s)
	path := filepath.Join(dir, ".theora", "data", "run.state")
	writeTestFile(t, path, `{"binary_revision":"child","auth_paused":null,"push_failed":{"count":2},"last_restart":{"reason":"switched"},"parent":{"restarts":3,"last_exit":1,"binary_revision":"old"}}`)
	var out bytes.Buffer
	if err := statusOutput(context.Background(), s, nil, &out, dir); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for _, part := range []string{"MAESTRO", `binary_revision: "child"`, `push_failed: {"count":2}`, `last_restart: {"reason":"switched"}`, `parent: {"restarts":3`, "부모 바이너리 revision ≠ head"} {
		if !strings.Contains(text, part) {
			t.Errorf("missing %s in %s", part, text)
		}
	}
	if strings.Contains(text, "auth_paused:") {
		t.Fatal(text)
	}
	server := httptest.NewServer(uiHandler(s, dir, "127.0.0.1:7470", testWakeAddress(t)))
	defer server.Close()
	checkUIResponse(t, server, "GET", "/status", 200, "부모 바이너리 revision ≠ head")
	writeTestFile(t, path, `{"auth_paused":null}`)
	out.Reset()
	if err := statusOutput(context.Background(), s, nil, &out, dir); err != nil || strings.Contains(out.String(), "MAESTRO") {
		t.Fatalf("empty: %s %v", &out, err)
	}
	writeTestFile(t, path, `bad json`)
	if err := statusOutput(context.Background(), s, nil, io.Discard, dir); err == nil {
		t.Fatal("bad state accepted")
	}
}

func TestChildEngineKeepsParentObservation(t *testing.T) {
	t.Parallel()
	dir := gitProject(t)
	cfg, deps := parentMaestroDeps(t, dir, tellScript(nil))
	parent := parentState{Restarts: 2, LastExit: 3, Revision: "parent"}
	if err := writeParentState(dir, parent); err != nil {
		t.Fatal(err)
	}
	state, err := readRunState(dir)
	if err != nil {
		t.Fatal(err)
	}
	deps.ParentState = state["parent"]
	// A failed single query exercises engine's state writer without an engine loop.
	deps.Provider = tellScript(func(context.Context, codex.Request) (codex.Response, error) {
		return codex.Response{}, codex.ErrProviderUnavailable
	})
	err = engine.MaestroOnce(context.Background(), deps, engine.Trigger{Task: graph.TaskRef{GoalID: "g", ID: "t"}})
	if err == nil {
		t.Fatal("expected provider failure")
	}
	state, err = readRunState(cfg.Project.Path)
	var got parentState
	if err != nil || json.Unmarshal(state["parent"], &got) != nil || got != parent {
		t.Fatalf("parent lost: %v %v", state, err)
	}
}
