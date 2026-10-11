package main

import (
	"bytes"
	"context"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
)

func TestRunPassesLandGateLimit(t *testing.T) {
	t.Parallel()
	for _, enabled := range []bool{true, false} {
		dir := gitProject(t)
		path := filepath.Join(dir, ".theora", "config", "theora.json")
		cfg, err := config.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		cfg.Limits.LandGate = enabled
		cfg.Limits.SharedPaths = []string{"docs/design/"}
		writeTestFile(t, filepath.Join(dir, ".theora", "config", "codex-auth.json"), `{"provider":"codex","account_id":"fixture-account","access_token":"fixture","refresh_token":"fixture","expires_at":"2099-01-01T00:00:00Z"}`)
		deps, closeStore, err := localRunDeps(t, context.Background(), cfg, slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil)))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { closeStore() })
		if deps.Limits.LandGate != enabled {
			t.Fatalf("startup land gate = %v; want %v", deps.Limits.LandGate, enabled)
		}
		if len(deps.Limits.SharedPaths) != 1 || deps.Limits.SharedPaths[0] != "docs/design/" {
			t.Fatalf("startup shared paths = %v", deps.Limits.SharedPaths)
		}
		cfg.Limits.LandGate = !enabled
		cfg.Limits.SharedPaths = []string{"README.md"}
		if err := config.Save(path, cfg); err != nil {
			t.Fatal(err)
		}
		next, err := deps.Reload(context.Background())
		if err != nil || next == nil || next.Limits.LandGate != !enabled {
			t.Fatalf("reload = %+v, %v; want land gate %v", next, err, !enabled)
		}
		if len(next.Limits.SharedPaths) != 1 || next.Limits.SharedPaths[0] != "README.md" {
			t.Fatalf("reload shared paths = %v", next.Limits.SharedPaths)
		}
	}
}
