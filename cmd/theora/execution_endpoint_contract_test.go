package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/store"
)

func caseExecutionHomeBoundary(t *testing.T) {
	testHome(t)
	t.Run("endpoint", checkHomeEndpoint)
	t.Run("parent-protocol", checkHomeParentProtocol)
	t.Run("state-scope", checkHomeStateScope)
}

func checkHomeEndpoint(t *testing.T) {
	testHome(t)
	project := t.TempDir()
	writeTestFile(t, filepath.Join(project, ".theora", "data", "core.sqlite3"), "not a database")
	port, owned, err := openExecutionPort(contractContext(t), project, nil)
	if err != nil || !owned {
		t.Fatal(owned, err)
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
	endpoint, err := readExecutionEndpoint()
	if err != nil || endpoint.PID != os.Getpid() {
		t.Fatal(endpoint, err)
	}
	if address, err := projectWakeAddress(contractContext(t), project, ""); err != nil || address != endpoint.Address {
		t.Fatal(address, err)
	}
	root, err := engineRoot()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"stale", "remote", "malformed"} {
		broken := endpoint
		if mode == "stale" {
			broken.PID++
		}
		if mode == "remote" {
			broken.Address = "192.0.2.1:1234"
		}
		data, err := json.Marshal(broken)
		if err != nil {
			t.Fatal(err)
		}
		if mode == "malformed" {
			data = []byte("{")
		}
		writeTestFile(t, runtimePath(root, "execution.json"), string(data))
		if _, err := readExecutionEndpoint(); err == nil {
			t.Fatal("accepted endpoint", mode)
		}
	}
}

func checkHomeParentProtocol(t *testing.T) {
	testHome(t)
	project := t.TempDir()
	for _, protocol := range []int{2, 3} {
		if err := writeParentState(parentState{PID: os.Getpid(), Protocol: protocol}); err != nil {
			t.Fatal(err)
		}
		err := checkChildExecution(contractContext(t), project)
		var restart parentRestartRequired
		if protocol == 2 && !errors.As(err, &restart) || protocol == 3 && err != nil {
			t.Fatal(protocol, err)
		}
	}
	state, err := readEngineState()
	if err != nil || string(state["parent_restart_required"]) != "true" {
		t.Fatal(state, err)
	}
	if _, err := os.Stat(filepath.Join(project, ".theora")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("parent check touched project", err)
	}
}

func checkHomeStateScope(t *testing.T) {
	testHome(t)
	root, err := engineRoot()
	if err != nil {
		t.Fatal(err)
	}
	project := t.TempDir()
	if err := writeChildState(root, map[string]json.RawMessage{"auth_paused": json.RawMessage(`{"at":"home-auth"}`)}); err != nil {
		t.Fatal(err)
	}
	if err := writeChildState(project, map[string]json.RawMessage{
		"auth_paused": json.RawMessage(`{"at":"old-project-auth"}`),
		"push_failed": json.RawMessage(`{"error":"project-push"}`),
	}); err != nil {
		t.Fatal(err)
	}
	lines, err := stateLines(contractContext(t), project)
	if err != nil || !strings.Contains(lines, "home-auth") || !strings.Contains(lines, "project-push") || strings.Contains(lines, "old-project-auth") {
		t.Fatal(lines, err)
	}
}

func executionTestProject(t *testing.T) (string, *store.Store) {
	dir := t.TempDir()
	configProject(t, dir)
	s, err := store.Open(filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	if _, err := s.SetRunControl(context.Background(), store.RunControl{Mode: store.ControlStopped}, nil); err != nil {
		t.Fatal(err)
	}
	setEndpointContract(t, dir, 1)
	return dir, s
}

func setEndpointContract(t *testing.T, dir string, contract int) {
	db, err := sql.Open("sqlite", filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec("UPDATE run_control SET execution_contract=? WHERE id=1", contract)
	if closeErr := db.Close(); err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
}
