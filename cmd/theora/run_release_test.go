package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/gitops"
)

func runLocalConfig(t *testing.T, dir string) config.Config {
	cfg, err := config.Load(filepath.Join(dir, ".theora", "config", "theora.json"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Roles.Implementer.Provider, cfg.Roles.Reviewer.Provider, cfg.Roles.Maestro.Provider, cfg.Roles.Briefer.Provider, cfg.Roles.Designer.Provider = "xai", "xai", "xai", "xai", "xai"
	writeTestFile(t, filepath.Join(dir, ".theora", "config", "xai-auth.json"), `{"provider":"xai","access_token":"test","refresh_token":"test","expires_at":"2099-01-01T00:00:00Z"}`)
	return cfg
}

func TestRunReleaseHostingWiring(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, mode := range []string{"on", "no-upstream", "gh-failed"} {
		t.Run(mode, func(t *testing.T) {
			dir := gitProject(t)
			gitTest(t, dir, "remote", "add", "fixture", t.TempDir())
			if mode == "no-upstream" {
				// Only the checkout tracks upstream; project.branch remains main.
				gitTest(t, dir, "update-ref", "refs/remotes/fixture/topic", "main")
				gitTest(t, dir, "switch", "-c", "topic", "--track", "fixture/topic")
			} else {
				gitTest(t, dir, "update-ref", "refs/remotes/fixture/main", "main")
				gitTest(t, dir, "branch", "--set-upstream-to=fixture/main", "main")
			}
			cfg := runLocalConfig(t, dir)
			var logs bytes.Buffer
			calls := 0
			check := func(context.Context, string) error {
				calls++
				if mode == "gh-failed" {
					return errors.New("not authenticated")
				}
				return nil
			}
			deps, closeDeps, err := localRunDeps(t, context.Background(), cfg, slog.New(slog.NewTextHandler(&logs, nil)), check)
			if err != nil {
				t.Fatal(err)
			}
			defer closeDeps()
			if mode == "on" {
				host, ok := deps.Hosting.(gitops.GitHub)
				if !ok || host.ProjectPath != dir || calls != 1 {
					t.Fatal(deps.Hosting, calls)
				}
				if !strings.Contains(logs.String(), "upstream: fixture; hosting: on") {
					t.Fatal(logs.String())
				}
			} else {
				if deps.Hosting != nil || !strings.Contains(logs.String(), "hosting: off") {
					t.Fatal(deps.Hosting, logs.String())
				}
				if mode == "no-upstream" && calls != 0 {
					t.Fatal(calls)
				}
				if mode == "gh-failed" && calls != 1 {
					t.Fatal(calls)
				}
				checkRunLocalRegistration(t, deps, dir)
			}
		})
	}
}

func checkRunLocalRegistration(t *testing.T, deps engine.Deps, dir string) {
	// Runtime registration keeps the startup decision, rather than
	// reloading configuration or probing gh on every designer registration.
	writeTestFile(t, filepath.Join(dir, ".theora", "config", "theora.json"), "invalid after startup")
	ctx := context.Background()
	warning, err := deps.RegisterGoal(ctx, []byte(issueSpec))
	if err != nil || warning != "" {
		t.Fatal(warning, err)
	}
	goal, err := deps.Store.Goal(ctx, "g")
	if err != nil || goal.Issue != 0 {
		t.Fatal(goal, err)
	}
}

func TestRunStartsWithoutUpstream(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := gitProject(t)
	cfg := runLocalConfig(t, dir)
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	build := func(ctx context.Context, cfg config.Config, logger *slog.Logger) (engine.Deps, func() error, error) {
		deps, closeDeps, err := localRunDeps(t, ctx, cfg, logger, func(context.Context, string) error { t.Fatal("gh without upstream"); return nil })
		deps.AfterTick = cancel
		return deps, closeDeps, err
	}
	if err := runEngine(ctx, cfg, logger, build, "127.0.0.1:0"); err != nil || ctx.Err() == nil {
		t.Fatal(err, logs.String())
	}
	if !strings.Contains(logs.String(), "upstream: none; hosting: off") {
		t.Fatal(logs.String())
	}
	repo, err := gitops.Open(context.Background(), dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	head, err := repo.RefHead(context.Background(), "refs/theora/main")
	local, _, localErr := repo.BranchHead(context.Background(), "main")
	if err != nil || localErr != nil || head == "" || head != local {
		t.Fatal(head, local, err, localErr)
	}
}

func TestRunRefusesSymbolicTheoraRef(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := gitProject(t)
	gitTest(t, dir, "symbolic-ref", "refs/theora/main", "refs/heads/main")
	var out, stderr bytes.Buffer
	code := execute(context.Background(), []string{"run", "--child"}, dir, &out, &stderr, "127.0.0.1:0", func(context.Context, string) error { t.Fatal("gh without upstream"); return nil })
	if code != 2 || !strings.Contains(stderr.String(), "refs/theora/main는 symbolic ref다: 지우고 다시 시작하라") {
		t.Fatal(code, stderr.String())
	}
}
