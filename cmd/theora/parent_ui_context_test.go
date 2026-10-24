package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
)

func caseParentUIContext(t *testing.T) {
	for _, settings := range []bool{false, true} {
		name := "without-home-settings"
		if settings {
			name = "with-home-settings"
		}
		t.Run(name, func(t *testing.T) {
			testHome(t)
			project := t.TempDir()
			writeTestFile(t, filepath.Join(project, ".theora", "config", "theora.json"), `{"project":{"branch":"main"}}`)
			if settings {
				writeTestFile(t, settingsPath(), `{}`)
			}
			quota := homeQuotaStore(t)
			if _, err := quota.Goals(contractContext(t)); err != nil {
				t.Fatal(err)
			}
			// Reaching this project-specific failure proves UI dispatch selected its Store, not the valid home database.
			data := filepath.Join(project, ".theora", "data")
			writeTestFile(t, data, "not a directory")
			opts := parentTestOptions(t, "fake", io.Discard, io.Discard)
			starts, launches := 0, 0
			opts.ui.start = func(_ string, command, path, _ string) (int, func() error, error) {
				starts++
				if command != "ui" || path != project {
					t.Fatalf("parent changed UI start context: %s %s, want %s", command, path, project)
				}
				a, err := parseArguments([]string{command, "--project", path}, t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
				code, err := dispatch(contractContext(t), a, a.project, io.Discard, io.Discard, opts.logger)
				var selected *os.PathError
				if code != 1 || !errors.As(err, &selected) || selected.Path != data {
					t.Fatalf("UI did not open the start project's Store: code=%d error=%v", code, err)
				}
				return 0, func() error { return nil }, nil
			}
			opts.launch = func(string, []string, parentOptions, *childStderr) (int, error) {
				launches++
				return 0, nil
			}
			cfg := config.Config{Project: config.Project{Path: project}}
			code, err := runParent(contractContext(t), cfg, []string{"run", "--child", "--project", project}, opts)
			if code != 0 || err != nil || starts != 1 || launches != 1 {
				t.Fatal(code, err, starts, launches)
			}
		})
	}
}
