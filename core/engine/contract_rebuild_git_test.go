package engine

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type rebuildReadGit struct {
	Git
	method string
	err    error
	cancel context.CancelFunc
}

func (g *rebuildReadGit) CommitExists(ctx context.Context, revision string) (bool, error) {
	exists, err := g.Git.CommitExists(ctx, revision)
	if g.method == "CommitExists" && g.err != nil {
		return false, g.err
	}
	return exists, err
}

func (g *rebuildReadGit) RemoteHead(ctx context.Context, remote, branch string) (string, error) {
	head, err := g.Git.RemoteHead(ctx, remote, branch)
	if g.method == "RemoteHead" && g.err != nil {
		return "", g.err
	}
	return head, err
}

func (g *rebuildReadGit) CommitsBetween(ctx context.Context, revision, head string) ([]string, error) {
	commits, err := g.Git.CommitsBetween(ctx, revision, head)
	if g.method == "CommitsBetween" && g.err != nil {
		if g.cancel != nil {
			g.cancel()
		}
		return commits, g.err
	}
	return commits, err
}

func (g *rebuildReadGit) BuildChanged(ctx context.Context, revision, head string) (bool, error) {
	changed, err := g.Git.BuildChanged(ctx, revision, head)
	if g.method == "BuildChanged" && g.err != nil {
		if g.cancel != nil {
			g.cancel()
		}
		return changed, g.err
	}
	return changed, err
}

func caseRebuildGitCancel(t *testing.T) {
	for _, method := range []string{"CommitsBetween", "BuildChanged"} {
		t.Run(method, func(t *testing.T) {
			t.Parallel()
			f, _ := newGoalBuild(t, oneTask())
			f.tick()
			head := f.commit(map[string]string{"core/change.go": "new binary\n"})
			f.moveMain(head)
			recordBuildGoal(f, head)
			ctx, cancel := context.WithCancel(f.ctx)
			defer cancel()
			f.e.deps.Git = &rebuildReadGit{Git: f.git, method: method, err: errors.New("git read failed"), cancel: cancel}
			if err := f.e.Tick(ctx); !errors.Is(err, context.Canceled) {
				t.Fatal("canceled judgment lost cancellation", err)
			}
			if len(f.calls(method)) != 1 || f.e.building != nil || f.e.buildTried != f.base || strings.Contains(f.log.String(), `"msg":"automatic rebuild failed"`) {
				t.Fatal("canceled judgment was not exercised or consumed a switch point", f.log.String())
			}
		})
	}
}

func caseRebuildGitRetry(t *testing.T) {
	t.Setenv("THEORA_REBUILD_SKIP", "")
	for _, method := range []string{"RemoteHead", "CommitExists", "CommitsBetween", "BuildChanged"} {
		t.Run(method, func(t *testing.T) {
			f := newFixture(t, oneTask(), nil)
			f.deps.Revision = func() string { return f.base }
			f.deps.BinaryPath = filepath.Join(t.TempDir(), "theora")
			f.e = New(f.deps)
			f.e.startAfter = f.clock.Now().Add(time.Hour)
			if err := f.e.Reset(f.ctx); err != nil {
				t.Fatal(err)
			}
			next := f.commit(map[string]string{"docs/change.md": "documentation\n"})
			f.moveMain(next)
			recordBuildGoal(f, next)
			g := &rebuildReadGit{Git: f.git, method: method, err: errors.New("git read failed")}
			f.e.deps.Git = g
			f.tick()
			requireText(t, f.log.String(), `"level":"WARN","msg":"automatic rebuild failed"`, `"error":"git read failed"`)
			diffCalls := 0
			if method == "BuildChanged" {
				diffCalls = 1
			}
			if f.e.buildHead == next || len(f.calls("BuildChanged")) != diffCalls {
				t.Fatal("failed lookup allowed a rebuild judgment")
			}
			calls, warnings := len(f.calls(method)), strings.Count(f.log.String(), `"level":"WARN"`)
			if calls == 0 {
				t.Fatal("git failure was not exercised")
			}
			f.clock.advance(time.Minute - time.Nanosecond)
			f.e.Wake()
			f.tick()
			if len(f.calls(method)) != calls || strings.Count(f.log.String(), `"level":"WARN"`) != warnings {
				t.Fatal("another wake repeated a lookup or warning before its retry deadline", f.log.String())
			}
			g.err = nil
			f.clock.advance(time.Nanosecond)
			f.tick()
			if len(f.calls(method)) <= calls || len(f.calls("BuildChanged")) != diffCalls+1 || f.e.buildHead != next || !f.e.buildOn {
				t.Fatal("lookup did not retry and judge the new head after one minute", f.log.String())
			}
			if strings.Count(f.log.String(), `"msg":"automatic rebuild failed"`) != 1 {
				t.Fatal("successful retry reported a rebuild failure", f.log.String())
			}
		})
	}
}
