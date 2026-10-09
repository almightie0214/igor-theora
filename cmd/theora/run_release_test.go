package main

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/gitops"
)

func TestRunReleaseHostingWiring(t *testing.T) {
	t.Parallel()
	dir := gitProject(t)
	cfg, err := config.Load(filepath.Join(dir, ".theora", "config", "theora.json"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Roles.Implementer.Provider, cfg.Roles.Reviewer.Provider, cfg.Roles.Maestro.Provider, cfg.Roles.Briefer.Provider = "xai", "xai", "xai", "xai"
	writeTestFile(t, filepath.Join(dir, ".theora", "config", "xai-auth.json"), `{"provider":"xai","access_token":"test","refresh_token":"test","expires_at":"2099-01-01T00:00:00Z"}`)
	for _, branch := range []string{"", "release"} {
		cfg.Project.ReleaseBranch = branch
		deps, closeDeps, err := localRunDeps(t, context.Background(), cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
		if err != nil {
			t.Fatal(err)
		}
		if err := closeDeps(); err != nil {
			t.Fatal(err)
		}
		if deps.ReleaseBranch != branch {
			t.Fatalf("release branch %q", deps.ReleaseBranch)
		}
		if branch == "" {
			if deps.Hosting != nil {
				t.Fatal("disabled release has Hosting")
			}
			continue
		}
		host, ok := deps.Hosting.(gitops.GitHub)
		if !ok || host.ProjectPath != dir {
			t.Fatalf("Hosting: %+v", deps.Hosting)
		}
	}
}
