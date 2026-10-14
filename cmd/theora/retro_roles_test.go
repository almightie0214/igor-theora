package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
)

func TestRunRolesRetroOptional(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cfg := config.Default(dir, filepath.Join(dir, "roles"))
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	client := func(string) (*codex.Client, error) { return nil, errors.New("offline") }
	roles, err := runRoles(t.Context(), cfg.Roles, client, logger)
	if err != nil || roles.Retro.Provider != "" || roles.Implementer.ContextTokens <= 0 {
		t.Fatalf("optional %+v %v", roles, err)
	}
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	reader := newSettingsReader(cfg, logger, func(_ context.Context, p string) (*codex.Client, error) { return client(p) })
	settings, err := reader.reload(t.Context())
	if err != nil || settings == nil || settings.Roles.Retro.Provider != "" || settings.Retro != cfg.Retro {
		t.Fatalf("reload %+v %v", settings, err)
	}
	cfg.Roles.Retro = cfg.Roles.Maestro
	cfg.Retro.Every = "7d"
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	settings, err = reader.reload(t.Context())
	if err != nil || settings == nil || settings.Roles.Retro.Model != cfg.Roles.Maestro.Model || settings.Retro.Every != "7d" {
		t.Fatalf("enabled reload %+v %v", settings, err)
	}
	assertRetroRoleLists(t, path, cfg)
}

func assertRetroRoleLists(t *testing.T, path string, cfg config.Config) {
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lists := consoleRoleLists(cfg.Roles)
	if len(lists["retro"]) != 1 {
		t.Fatalf("lists %+v", lists)
	}
	if _, err := config.SaveRoles(path, cfg.Roles, fmt.Sprintf("%x", sha256.Sum256(raw))); err != nil {
		t.Fatal(err)
	}
}
