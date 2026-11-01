package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
)

// A project file carries the project member alone.
func writeTestProjectConfig(t *testing.T, path string, project config.Project) {
	data, err := json.Marshal(map[string]any{"project": project})
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, path, string(data))
}

func configProject(t *testing.T, dir string) {
	testHome(t)
	if _, err := os.Stat(settingsPath()); errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(settingsDir(), 0700); err != nil {
			t.Fatal(err)
		}
		cfg := config.Default(dir, config.DefaultRoles(dir))
		role := config.Role{Provider: "codex", Model: "gpt-6.1-sol", Effort: "high"}
		cfg.Roles = config.Roles{Implementer: role, Reviewer: role}
		data, err := json.Marshal(cfg)
		if err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, settingsPath(), string(data))
	}
	if err := initialize(arguments{project: dir, branch: "main"}, dir); err != nil {
		t.Fatal(err)
	}
	if err := draftGate(dir, io.Discard); err != nil {
		t.Fatal(err)
	}
}
