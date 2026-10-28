package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

func caseProjectRegistryHomeWake(t *testing.T) {
	testHome(t)
	port, _, err := openExecutionPort(contractContext(t), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer port.listener.Close()
	remove, err := publishExecutionEndpoint(port)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := remove(); err != nil {
			t.Error(err)
		}
	}()
	project, s := projectStore(t)
	designOK(t, s.Close())
	if err := projectRegistryUpdate(func(registry *projectRegistry) error {
		registry.Projects = append(registry.Projects, projectEntry{Name: "new", Path: project})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := acceptTestConnection(t, port.listener).Close(); err != nil {
		t.Fatal(err)
	}
	// A project may disappear after registration; removing it must not recreate its state.
	designOK(t, os.Rename(filepath.Join(project, ".theora"), filepath.Join(t.TempDir(), "state")))
	var out bytes.Buffer
	if code, err := projectRemove(contractContext(t), "new", &out); code != 0 || err != nil {
		t.Fatal(code, err, out.String())
	}
	if err := acceptTestConnection(t, port.listener).Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(project, ".theora")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("registry wake created project state", err)
	}
}

func caseEventsEngineLock(t *testing.T) {
	testHome(t)
	root, err := engineRoot()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, ".theora", "data", "engine.lock")
	release, acquired, err := codex.TryLockFile(path)
	if err != nil || !acquired {
		t.Fatal(acquired, err)
	}
	project := t.TempDir()
	code, compactErr := eventsCompact(contractContext(t), project, io.Discard, io.Discard)
	if err := release(); err != nil {
		t.Fatal(err)
	}
	if code != 1 || compactErr == nil || compactErr.Error() != "theora run이 실행 중이다" {
		t.Fatal("compact did not reject the engine before DB access", code, compactErr)
	}
	if _, err := os.Stat(filepath.Join(project, ".theora")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("rejected compact created project state", err)
	}
	s, err := store.Open(filepath.Join(project, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	out := compactLockWriter{t: t, path: path}
	if code, err := eventsCompact(contractContext(t), project, out, io.Discard); code != 0 || err != nil {
		t.Fatal(code, err)
	}
}

type compactLockWriter struct {
	t    *testing.T
	path string
}

func (w compactLockWriter) Write(data []byte) (int, error) {
	release, acquired, err := codex.TryLockFile(w.path)
	if err != nil {
		w.t.Error(err)
		return 0, err
	}
	if acquired {
		err := errors.Join(errors.New("compact released engine.lock before finishing"), release())
		w.t.Error(err)
		return 0, err
	}
	return len(data), nil
}
