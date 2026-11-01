package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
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
