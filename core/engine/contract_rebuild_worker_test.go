package engine

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
)

func caseRebuildSkip(t *testing.T) {
	for _, input := range []struct {
		name, format, movement, skip string
		build                        bool
	}{
		{"same", "sha1", "same", "head", false},
		{"docs", "sha1", "docs", "head", false},
		{"build", "sha1", "build", "head", true},
		{"diverged-build", "sha1", "diverged-build", "head", true},
		{"diverged-docs", "sha1", "diverged-docs", "head", false},
		{"older", "sha1", "older", "head", false},
		{"sha256", "sha256", "same", "head", false},
		{"empty", "sha1", "same", "", true},
		{"short", "sha1", "same", "short", true},
		{"nonhex", "sha1", "same", strings.Repeat("g", 40), true},
		{"unknown", "sha1", "same", strings.Repeat("f", 40), true},
	} {
		t.Run(input.name, func(t *testing.T) {
			c, failed := rebuildSkipHistory(t, input.format, input.movement)
			skip, baseline := input.skip, c.base
			if skip == "head" {
				skip, baseline = failed, failed
			} else if skip == "short" {
				skip = failed[:12]
			}
			t.Setenv("THEORA_REBUILD_SKIP", skip)
			log := &testLog{}
			e := New(Deps{Git: c.git, Branch: "main", ProjectPath: c.dir, Clock: newClock(),
				Revision: func() string { return c.base }, Logger: slog.New(slog.NewJSONHandler(log, nil)),
				BuildCommand: func(context.Context, string, []string, gate.Options) (gate.CommandResult, error) {
					return gate.CommandResult{}, errors.New("fixture build finished")
				}})
			c.must(e.initRebuild(c.ctx))
			if !e.buildOn || e.buildTried != baseline || e.state.BinaryRevision != c.base {
				t.Fatalf("initial revision: enabled=%t tried=%s binary=%s", e.buildOn, e.buildTried, e.state.BinaryRevision)
			}
			if baseline == c.base && !strings.Contains(log.String(), `"level":"WARN"`) {
				t.Fatal("invalid skip did not warn", log.String())
			}
			c.must(e.checkRebuild(c.ctx))
			if (e.building != nil) != input.build {
				t.Fatalf("build started=%t want=%t; logs=%s", e.building != nil, input.build, log.String())
			}
			if e.building != nil {
				out := awaitSignal(t, c.ctx, e.building.done)
				e.building.done <- out
				c.must(e.collectBuild(c.ctx))
				if out.err == nil || !strings.Contains(out.err.Error(), "fixture build finished") {
					t.Fatalf("build did not reach command: %v", out.err)
				}
			}
		})
	}
}

func rebuildSkipHistory(t *testing.T, format, movement string) (*gitContract, string) {
	c := &gitContract{t: t, ctx: testContext(t), dir: t.TempDir()}
	c.command("init", "-b", "main", "--object-format="+format)
	c.command("config", "user.name", "Fixture")
	c.command("config", "user.email", "fixture@local")
	c.write(c.dir, "core/change.go", "base\n")
	c.command("add", ".")
	c.command("commit", "-qm", "Initial fixture")
	c.base = c.command("rev-parse", "HEAD")
	c.write(c.dir, "core/change.go", "failed\n")
	c.command("add", ".")
	c.command("commit", "-qm", "Failed binary source")
	failed := c.command("rev-parse", "HEAD")
	if strings.HasPrefix(movement, "diverged") || movement == "older" {
		c.command("checkout", "--detach", c.base)
	}
	if movement != "same" && movement != "older" {
		body := "failed\n"
		if strings.HasSuffix(movement, "build") {
			body = "next\n"
		}
		c.write(c.dir, "core/change.go", body)
		c.write(c.dir, "docs/change.md", "documentation\n")
		c.command("add", ".")
		c.command("commit", "-qm", "Judgment head")
	}
	repo, err := gitops.Open(c.ctx, c.dir, "main")
	c.must(err)
	c.git = RepoGit{Repo: repo}
	_, err = c.git.CasRef(c.ctx, "refs/theora/main", c.command("rev-parse", "HEAD"), "")
	c.must(err)
	return c, failed
}

func commitBuildFile(f *fixture, path, body string) {
	f.moveMain(f.commit(map[string]string{path: body}))
}

func awaitBuild(f *fixture, job *buildJob) {
	t := f.t
	if job == nil {
		t.Fatal("rebuild did not launch a worker")
	}
	select {
	case out := <-job.done:
		job.done <- out
	case <-f.waitCtx.Done():
		t.Fatal("rebuild worker did not finish")
	}
}

func caseRebuildWorkerAllowsActionsAndCompletedAttempts(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.deps.Revision = func() string { return f.base }
	entered, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	f.deps.BuildCommand = func(ctx context.Context, _ string, _ []string, _ gate.Options) (gate.CommandResult, error) {
		close(entered)
		select {
		case <-ctx.Done():
			return gate.CommandResult{}, ctx.Err()
		case <-release:
			return gate.CommandResult{}, errors.New("fixture build finished")
		}
	}
	f.e = New(f.deps)
	f.e.startAfter = f.clock.Now().Add(time.Hour)
	commitBuildFile(f, "core/change.go", "change\n")
	ticked := make(chan error, 1)
	go func() { ticked <- f.e.Tick(f.ctx) }()
	awaitSignal(t, f.waitCtx, entered)
	select {
	case err := <-ticked:
		if err != nil {
			t.Fatal(err)
		}
	case <-f.waitCtx.Done():
		t.Fatal("tick waited for rebuild")
	}
	acted := make(chan error, 1)
	a := maestroActions{ctx: f.ctx, engine: f.e}
	go func() { acted <- a.apply(func() error { return nil }) }()
	select {
	case err := <-acted:
		if err != nil {
			t.Fatal(err)
		}
	case <-f.waitCtx.Done():
		t.Fatal("Maestro action waited for rebuild")
	}
	f.e.startAfter = time.Time{}
	f.done()
	if f.task("t1").Status != graph.Done || len(f.e.active) != 0 || len(f.e.building.done) != 0 {
		t.Fatal("attempt collection did not progress while rebuild remained blocked")
	}

	if err := f.e.stop(f.ctx); err != nil {
		t.Fatal(err)
	}
}
