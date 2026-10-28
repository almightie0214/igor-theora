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

func caseRebuildGitRetry(t *testing.T) {
	t.Setenv("THEORA_REBUILD_SKIP", "")
	for _, method := range []string{"RemoteHead", "CommitExists"} {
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
			if f.e.buildHead == next || len(f.calls("BuildChanged")) != 0 {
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
			if len(f.calls(method)) <= calls || len(f.calls("BuildChanged")) != 1 || f.e.buildHead != next || !f.e.buildOn {
				t.Fatal("lookup did not retry and judge the new head after one minute", f.log.String())
			}
			if strings.Count(f.log.String(), `"msg":"automatic rebuild failed"`) != 1 {
				t.Fatal("successful retry reported a rebuild failure", f.log.String())
			}
		})
	}
}
