package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// A parent fixture completes one project's host admission before publishing the host checkpoint.
func coldChildControl(ctx context.Context, project string, a arguments, opts parentOptions) (int, error) {
	s, err := store.Open(filepath.Join(project, ".theora", "data", "core.sqlite3"))
	if err != nil {
		return 1, err
	}
	h := &engineHost{coldStart: a.coldStart, startAll: a.start, checkUI: func(ctx context.Context) error { return checkParentUIExecution(ctx, project, opts) }}
	err = errors.Join(h.activate(ctx, project, s), s.Close())
	if err == nil {
		root, failure := engineRoot()
		err = failure
		if err == nil {
			err = writeChildState(root, map[string]json.RawMessage{"cold_done": json.RawMessage(fmt.Sprint(a.coldStart))})
		}
	}
	return resultCode(err), err
}

func hostStartupFailure(t *testing.T) {
	for _, source := range []bool{false, true} {
		t.Run(map[bool]string{false: "no source", true: "source"}[source], func(t *testing.T) {
			h, model := newHostFixture(t)
			entry := hostEntry(t, "source")
			head := strings.Repeat("a", 40)
			h.revision = func() string { return head }
			build := h.build
			h.build = func(ctx context.Context, cfg config.Config, logger *slog.Logger) (engine.Deps, func() error, error) {
				deps, close, err := build(ctx, cfg, logger)
				deps.Git = hostSourceGit{hostGit: hostGit{chatWriteGit: chatWriteGit{dir: cfg.Project.Path}}, present: source}
				deps.Revision = func() string { return "" }
				return deps, close, err
			}
			designOK(t, writeParentState(parentState{ReplaceFailed: &parentReplaceFailed{Revision: head, Binary: "theora.exe", Exit: 1, Stderr: "startup failure"}}))
			hostRegistry(t, entry)
			if source {
				startHostFixture(t, h, model)
				if req := hostCall(t, model.calls); !strings.Contains(req.CacheKey, "/replace-"+head[:12]+"/startup-fix/") {
					t.Fatal("host did not run the source project's startup correction", req.CacheKey)
				}
			} else {
				designOK(t, h.loadSettings(contractContext(t)))
				h.startupGoal(contractContext(t))
			}
			s, err := store.Open(filepath.Join(entry.Path, ".theora", "data", "core.sqlite3"))
			designOK(t, err)
			defer s.Close()
			goals, err := s.Goals(contractContext(t))
			designOK(t, err)
			if len(goals) != boolCount(source) {
				t.Fatal("source ownership did not bound correction registration", goals)
			}
			if source {
				state, err := s.TaskExecution(contractContext(t), graph.TaskRef{GoalID: "replace-" + head[:12], ID: "startup-fix"})
				designOK(t, err)
				if !state.Selected {
					t.Fatal("startup correction was not selected", state)
				}
			}
		})
	}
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
	designOK(t, writeParentState(parentState{PID: os.Getpid(), Protocol: 3, ExecutionContract: 1}))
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
