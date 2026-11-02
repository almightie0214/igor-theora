package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

// A parent fixture completes one project's host admission before publishing the host checkpoint.
func coldChildControl(ctx context.Context, project string, a arguments, opts parentOptions) (int, error) {
	s, err := store.Open(filepath.Join(project, ".theora", "data", "core.sqlite3"))
	if err != nil {
		return 1, err
	}
	h := &engineHost{coldStart: a.coldStart, startAll: a.start}
	err = errors.Join(h.resetColdStart(ctx, project), s.Close())
	if err == nil {
		root, failure := engineRoot()
		err = failure
		if err == nil {
			err = writeChildState(root, map[string]json.RawMessage{"cold_done": json.RawMessage(fmt.Sprint(a.coldStart))})
		}
	}
	return resultCode(err), err
}

func homeQuotaStore(t *testing.T) *store.Store {
	root, err := engineRoot()
	designOK(t, err)
	s, err := store.Open(filepath.Join(root, ".theora", "data", "core.sqlite3"))
	designOK(t, err)
	t.Cleanup(func() { designOK(t, s.Close()) })
	return s
}

func hostOutsideProject(t *testing.T) {
	testHome(t)
	outside := t.TempDir()
	ctx, cancel := context.WithCancel(contractContext(t))
	cancel()
	designOK(t, writeParentState(parentState{PID: os.Getpid()}))
	if code := execute(ctx, []string{"run", "--child"}, outside, io.Discard, io.Discard, ""); code != 0 {
		t.Fatal("run required project settings outside a project", code)
	}
	if _, err := os.Stat(filepath.Join(outside, ".theora")); !os.IsNotExist(err) {
		t.Fatal("run created project state outside a project", err)
	}
	writeTestFile(t, settingsPath(), "{")
	if code := execute(ctx, []string{"run", "--child"}, outside, io.Discard, io.Discard, ""); code != 2 {
		t.Fatal("invalid home settings did not return configuration exit", code)
	}
}

func hostWireLocks(t *testing.T) {
	testHome(t)
	ctx := contractContext(t)
	root, err := engineRoot()
	designOK(t, err)
	writeTestFile(t, filepath.Join(root, ".theora", "data", "parent.lock"), "old contents")
	writeTestFile(t, filepath.Join(root, ".theora", "data", "engine.lock"), "old contents")
	release, err := lockEngineFile("engine")
	designOK(t, err)
	defer func() {
		if release != nil {
			_ = release()
		}
	}()
	if code, err := runChild(ctx, root, runHost(ctx, arguments{}, quietLogger())); code != 2 || !errors.Is(err, errEngineRunning) {
		t.Fatal("orphan child ownership did not refuse a new worker", code, err)
	}
	parent, err := lockEngineFile("parent")
	designOK(t, err)
	opts := parentTestOptions(t, "fake", io.Discard, io.Discard)
	opts.launch = func(string, []string, parentOptions, *childStderr) (int, error) {
		t.Fatal("duplicate parent launched")
		return 0, nil
	}
	if code, err := runParent(ctx, config.Config{}, []string{"run", "--child"}, opts); code != 2 || !errors.Is(err, errEngineRunning) {
		t.Fatal("parent ownership not exclusive", code, err)
	}
	designOK(t, parent())
	designOK(t, release())
	release = nil
	for _, name := range []string{"parent", "engine"} {
		unlock, err := lockEngineFile(name)
		designOK(t, err)
		designOK(t, unlock())
		if _, err := os.Stat(filepath.Join(root, ".theora", "data", name+".lock")); err != nil {
			t.Fatal("OS lock file was deleted", err)
		}
	}
}
