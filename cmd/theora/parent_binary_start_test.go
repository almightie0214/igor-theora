package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
)

func inPlaceStartFailure(t *testing.T) {
	testHome(t)
	ctx := contractContext(t)
	project, s := executionTestProject(t)
	opts := parentTestOptions(t, "theora.exe", io.Discard, io.Discard)
	head := strings.Repeat("a", 40)
	repo := &binaryStartGit{chatWriteGit: chatWriteGit{dir: project}}
	role := engine.Role{Provider: "codex", Model: "fixture", ContextTokens: 200000}
	deps := engine.Deps{Store: s, Git: repo, Provider: &chatWriteProvider{}, Clock: binaryStartClock{Clock: opts.clock, parent: ctx}, Logger: opts.logger,
		ProjectPath: project, Branch: "main", BinaryPath: opts.binary, Revision: func() string { return head },
		Limits: engineLimits(config.Default(project, "")), Roles: engine.Roles{Implementer: role, Reviewer: role, Maestro: role}}
	calls := 0
	opts.launch = func(binary string, _ []string, launch parentOptions, tail *childStderr) (int, error) {
		calls++
		switch calls {
		case 1:
			writeTestFile(t, binary+".new", head)
			return runChild(ctx, project, &engine.ErrRestartInto{})
		case 2:
			err := runBinaryStartFailure(t, ctx, project, deps, repo)
			fmt.Fprint(tail, err)
			return runChild(ctx, project, err)
		case 3:
			data, err := os.ReadFile(binary)
			state := savedParent(t, project)
			if err != nil || string(data) != strings.Repeat("0", 40) || state.Installed != string(data) || state.ReplaceFailed == nil || state.ReplaceFailed.Revision != head {
				t.Fatal("startup failure did not return to the old image", string(data), state, err)
			}
			if !strings.Contains(state.ReplaceFailed.Stderr, "integration startup failure") {
				t.Fatal("cleanup hid the startup cause", state.ReplaceFailed)
			}
			checkChildLaunchEnv(t, launch.childEnv, head)
			return 0, nil
		default:
			t.Fatal("unbounded retry", calls)
		}
		return 0, nil
	}
	code, err := superviseChildren(ctx, config.Default(project, ""), []string{"run", "--child"}, opts)
	if code != 0 || err != nil || calls != 3 {
		t.Fatal(code, err, calls)
	}
}

func runBinaryStartFailure(t *testing.T, ctx context.Context, project string, deps engine.Deps, repo *binaryStartGit) error {
	release, acquired, err := codex.TryLockFile(deps.BinaryPath + ".lock")
	if release != nil {
		defer release()
	}
	if err != nil || acquired {
		t.Fatal("parent must hold the installation lock", acquired, err)
	}
	port, _, err := openExecutionPort(ctx, project, []string{"127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	started := deps.Clock.Now()
	err = serveChild(ctx, project, deps, port, nil)
	if !repo.prepared || err == nil || !strings.Contains(err.Error(), "integration startup failure") || !deps.Clock.Now().Equal(started) {
		t.Fatal("child startup failure was not returned in the quick window", repo.prepared, err)
	}
	return err
}

type binaryStartClock struct {
	engine.Clock
	parent context.Context
}

// No wall clock advances the installation window; a blocked child must be bounded by the test's shared deadline.
func (c binaryStartClock) WithTimeout(ctx context.Context, _ time.Duration) (context.Context, context.CancelFunc) {
	if deadline, ok := c.parent.Deadline(); ok {
		return context.WithDeadline(ctx, deadline)
	}
	return context.WithCancel(ctx)
}

type binaryStartGit struct {
	chatWriteGit
	prepared bool
}

func (g *binaryStartGit) PrepareIntegration(context.Context) (string, error) {
	g.prepared = true
	return "", errors.New("integration startup failure")
}

func (g *binaryStartGit) CommitExists(context.Context, string) (bool, error) { return true, nil }
