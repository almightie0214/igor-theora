package main

import (
	"context"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func caseRunParentRefusesSecondParent(t *testing.T) {
	testHome(t)
	dir := t.TempDir()
	root, err := engineRoot()
	if err != nil {
		t.Fatal(err)
	}
	release, acquired, err := codex.TryLockFile(filepath.Join(root, ".theora", "data", "parent.lock"))
	if err != nil || !acquired {
		t.Fatal(acquired, err)
	}
	defer func() {
		if err := release(); err != nil {
			t.Error(err)
		}
	}()
	first := parentState{PID: os.Getppid(), Restarts: 2, Revision: "first"}
	if err := writeParentState(first); err != nil {
		t.Fatal(err)
	}
	if err := writeRuntimeSignal(dir, "stop"); err != nil {
		t.Fatal(err)
	}
	opts := parentTestOptions(t, "unused", io.Discard, io.Discard)
	opts.launch = func(string, []string, parentOptions, *childStderr) (int, error) {
		t.Error("second parent launched")
		return 0, nil
	}
	code, err := runParent(context.Background(), config.Default(dir, ""), []string{"run", "--child"}, opts)
	if code != 2 || err == nil {
		t.Fatal(code, err)
	}
	if got := savedParent(t, dir); got != first {
		t.Fatal(got)
	}
	if _, err := os.Stat(runtimePath(root, "stop")); err != nil {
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
	parent, err := readParentState()
	if err != nil {
		t.Fatal(err)
	}
	return parent
}
