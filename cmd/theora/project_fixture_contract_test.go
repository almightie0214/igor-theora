package main

import (
	"errors"
	"io"
	"os"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
)

func configProject(t *testing.T, dir string) {
	testHome(t)
	if _, err := os.Stat(settingsPath()); errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(settingsDir(), 0700); err != nil {
			t.Fatal(err)
		}
		cfg := config.Default(dir, config.DefaultRoles(dir))
		role := config.Role{Provider: "codex", Model: "gpt-6.1-sol", Effort: "high"}
		cfg.Roles = config.Roles{Implementer: role, Reviewer: role, Maestro: role, Briefer: role}
		if err := config.Save(settingsPath(), cfg); err != nil {
			t.Fatal(err)
		}
	}
	if err := initialize(arguments{project: dir, branch: "main"}, dir); err != nil {
		t.Fatal(err)
	}
	if err := draftGate(dir, io.Discard); err != nil {
		t.Fatal(err)
	}
}
