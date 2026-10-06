package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"time"

	"github.com/almightie0214/igor-theora/core/gate"
)

// ErrRestartInto requests a binary switch after Run has stopped its workers.
type ErrRestartInto struct{ Binary string }

type buildOutcome struct {
	binary string
	err    error
}

type buildJob struct {
	head   string
	cancel context.CancelFunc
	done   chan buildOutcome
}

func (e *ErrRestartInto) Error() string { return "restart into " + e.Binary }

// BinaryRevision returns the running binary's embedded VCS revision.
func BinaryRevision() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	for _, setting := range info.Settings {
		if setting.Key == "vcs.revision" {
			return setting.Value
		}
	}
	return ""
}

// Called under mu, before admitting new work, including while auth is paused.
func (e *Engine) checkRebuild(ctx context.Context) error {
	if e.building != nil {
		select {
		case out := <-e.building.done:
			j := e.building
			e.building = nil
			j.cancel()
			if out.err != nil {
				return e.buildWarning(ctx, j.head, out.err)
			}
			return &ErrRestartInto{Binary: out.binary}
		default:
			return nil
		}
	}
	if !e.buildChecked {
		if err := e.initRebuild(ctx); err != nil {
			return err
		}
	}
	if !e.buildOn {
		return nil
	}
	head, err := e.deps.Git.Head(ctx)
	if err != nil {
		return err
	}
	if head == e.buildHead {
		return nil
	}
	e.buildHead = head
	if head == e.state.BinaryRevision || e.buildFailed[head] {
		return nil
	}
	changed, err := e.deps.Git.BuildChanged(ctx, e.state.BinaryRevision, head)
	if err != nil {
		return e.buildWarning(ctx, head, err)
	}
	if !changed {
		return nil
	}
	workCtx, cancel := context.WithCancel(ctx)
	j := &buildJob{head: head, cancel: cancel, done: make(chan buildOutcome, 1)}
	e.building = j
	go func() {
		defer cancel()
		binary, err := e.buildBinary(workCtx, head)
		j.done <- buildOutcome{binary: binary, err: err}
		e.Wake()
	}()
	return nil
}

func (e *Engine) initRebuild(ctx context.Context) error {
	revision := e.state.BinaryRevision
	exists := false
	if revision != "" {
		var err error
		exists, err = e.deps.Git.CommitExists(ctx, revision)
		if err != nil {
			return err
		}
	}
	e.buildChecked, e.buildOn = true, exists
	e.stateMu.Lock()
	e.writeStateLocked()
	e.stateMu.Unlock()
	if !exists {
		e.deps.Logger.Info("automatic rebuild disabled: binary revision absent from project repository", "binary_revision", revision)
	}
	return nil
}

func (e *Engine) buildWarning(ctx context.Context, head string, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if e.buildFailed == nil {
		e.buildFailed = make(map[string]bool)
	}
	e.buildFailed[head] = true
	e.deps.Logger.Warn("automatic rebuild failed", "head", head, "error", err)
	return nil
}

func (e *Engine) buildBinary(ctx context.Context, head string) (string, error) {
	path := filepath.Join(e.deps.ProjectPath, ".theora", "worktrees", "build")
	if err := e.removeTaskTree(ctx, path, ""); err != nil {
		return "", err
	}
	if err := e.deps.Git.AddWorktree(ctx, path, "", head); err != nil {
		return "", err
	}
	binary, err := e.buildCommands(ctx, path, head)
	cleanup, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	return binary, errors.Join(err, e.removeTaskTree(cleanup, path, ""))
}

func (e *Engine) buildCommands(ctx context.Context, path, head string) (string, error) {
	executable, err := os.Executable()
	if err != nil {
		return "", err
	}
	// Head is a full object id supplied by Git.
	if len(head) < 12 {
		return "", fmt.Errorf("build head is not a full object id")
	}
	dir, err := filepath.Abs(filepath.Join(e.deps.ProjectPath, ".theora", "runtime"))
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	binary := filepath.Join(dir, "theora-"+head[:12]+filepath.Ext(executable))
	buildCtx, cancel := e.deps.Clock.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	opts := gate.Options{Timeout: 10 * time.Minute}
	for _, argv := range [][]string{{"go", "build", "-o", binary, "./cmd/theora"}, {binary, "version"}} {
		result, err := e.deps.BuildCommand(buildCtx, path, argv, opts)
		if err != nil {
			return "", err
		}
		if result.ExitCode != 0 {
			return "", fmt.Errorf("%s exited %d", argv[0], result.ExitCode)
		}
	}
	return gate.BinaryWithin(dir, binary)
}
