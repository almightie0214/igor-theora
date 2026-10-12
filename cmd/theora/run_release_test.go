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
	cfg.Roles.Implementer.Provider, cfg.Roles.Reviewer.Provider, cfg.Roles.Maestro.Provider, cfg.Roles.Briefer.Provider, cfg.Roles.Designer.Provider = "xai", "xai", "xai", "xai", "xai"
	writeTestFile(t, filepath.Join(dir, ".theora", "config", "xai-auth.json"), `{"provider":"xai","access_token":"test","refresh_token":"test","expires_at":"2099-01-01T00:00:00Z"}`)
	deps, closeDeps, err := localRunDeps(t, context.Background(), cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if err := closeDeps(); err != nil {
		t.Fatal(err)
	}
	if deps.ReleaseBranch != "" {
		t.Fatalf("removed setting wired: %q", deps.ReleaseBranch)
	}
	host, ok := deps.Hosting.(gitops.GitHub)
	if !ok || host.ProjectPath != dir {
		t.Fatalf("Hosting %+v", deps.Hosting)
	}
}
