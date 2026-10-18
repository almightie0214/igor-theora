package main

import (
	"context"
	"encoding/json"
	"github.com/almightie0214/igor-theora/core/config"
	"io"
	"os"
	"testing"
)

func caseRunParentRefusesSecondParent(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	first := parentState{PID: os.Getppid(), Restarts: 2, Revision: "first"}
	if err := writeParentState(dir, first); err != nil {
		t.Fatal(err)
	}
	if err := writeRuntimeSignal(dir, "stop"); err != nil {
		t.Fatal(err)
	}
	opts := parentTestOptions("unused", io.Discard, io.Discard)
	opts.launch = func(string, []string, parentOptions, *childStderr) (int, error) {
		t.Error("second parent launched")
		return 0, nil
	}
	code, err := runParent(context.Background(), config.Default(dir, ""), []string{"run", "--child"}, opts)
	if code != 1 || err == nil {
		t.Fatal(code, err)
	}
	if got := savedParent(t, dir); got != first {
		t.Fatal(got)
	}
	if _, err := os.Stat(runtimePath(dir, "stop")); err != nil {
		t.Fatal(err)
	}
	if err := clearParentPID(dir); err != nil {
		t.Fatal(err)
	}
	if savedParent(t, dir) != first {
		t.Fatal("cleared another parent")
	}
}

func savedParent(t *testing.T, dir string) parentState {
	state, err := readRunState(dir)
	if err != nil {
		t.Fatal(err)
	}
	var parent parentState
	if err := json.Unmarshal(state["parent"], &parent); err != nil {
		t.Fatal(err)
	}
	return parent
}
