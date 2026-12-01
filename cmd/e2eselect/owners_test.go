package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestValidateOwners(t *testing.T) {
	t.Parallel()
	t.Run("valid_full_mapping", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeFiles(t, root, baseConsoleFiles())
		layout, err := discoverTargets(root)
		if err != nil {
			t.Fatalf("discoverTargets: %v", err)
		}
		owners, err := loadAndValidateOwners(root, layout)
		if err != nil {
			t.Fatalf("loadAndValidateOwners: %v", err)
		}
		if len(owners) != 14 {
			t.Fatalf("owners count = %d; want 14", len(owners))
		}
	})

	cases := []struct {
		name      string
		mutate    func(t *testing.T, root string)
		wantError string
	}{
		{
			name: "missing_spec_entry",
			mutate: func(t *testing.T, root string) {
				writeFiles(t, root, map[string]string{"web/e2e/unregistered.spec.ts": "export const x = 1;\n"})
			},
			wantError: "unregistered.spec.ts",
		},
		{
			name: "stale_deleted_spec_entry",
			mutate: func(t *testing.T, root string) {
				writeFiles(t, root, map[string]string{
					"web/e2e/owners.json": `{"boot.spec.ts":["boot"],"usage.spec.ts":["usage"],"history.spec.ts":["history"],"board.spec.ts":["board"],"graph.spec.ts":["graph"],"inbox.spec.ts":["inbox"],"projects.spec.ts":["projects"],"workspace.spec.ts":["workspace"],"settings.spec.ts":["settings"],"accounts.spec.ts":["accounts"],"assistant.spec.ts":["assistant"],"theme.spec.ts":["theme"],"decisions.spec.ts":["decisions"],"log.spec.ts":["log"],"ghost.spec.ts":["boot"]}`,
				})
			},
			wantError: "ghost.spec.ts",
		},
		{
			name: "empty_target_array",
			mutate: func(t *testing.T, root string) {
				writeFiles(t, root, map[string]string{
					"web/e2e/owners.json": `{"boot.spec.ts":[],"usage.spec.ts":["usage"],"history.spec.ts":["history"],"board.spec.ts":["board"],"graph.spec.ts":["graph"],"inbox.spec.ts":["inbox"],"projects.spec.ts":["projects"],"workspace.spec.ts":["workspace"],"settings.spec.ts":["settings"],"accounts.spec.ts":["accounts"],"assistant.spec.ts":["assistant"],"theme.spec.ts":["theme"],"decisions.spec.ts":["decisions"],"log.spec.ts":["log"]}`,
				})
			},
			wantError: "boot.spec.ts",
		},
		{
			name: "duplicate_target",
			mutate: func(t *testing.T, root string) {
				writeFiles(t, root, map[string]string{
					"web/e2e/owners.json": `{"boot.spec.ts":["boot","boot"],"usage.spec.ts":["usage"],"history.spec.ts":["history"],"board.spec.ts":["board"],"graph.spec.ts":["graph"],"inbox.spec.ts":["inbox"],"projects.spec.ts":["projects"],"workspace.spec.ts":["workspace"],"settings.spec.ts":["settings"],"accounts.spec.ts":["accounts"],"assistant.spec.ts":["assistant"],"theme.spec.ts":["theme"],"decisions.spec.ts":["decisions"],"log.spec.ts":["log"]}`,
				})
			},
			wantError: "boot.spec.ts",
		},
		{
			name: "unknown_target_typo",
			mutate: func(t *testing.T, root string) {
				writeFiles(t, root, map[string]string{
					"web/src/screens/helper/util.ts": "export const u = 1;\n",
					"web/e2e/owners.json":            `{"boot.spec.ts":["boot"],"usage.spec.ts":["helper"],"history.spec.ts":["history"],"board.spec.ts":["board"],"graph.spec.ts":["graph"],"inbox.spec.ts":["inbox"],"projects.spec.ts":["projects"],"workspace.spec.ts":["workspace"],"settings.spec.ts":["settings"],"accounts.spec.ts":["accounts"],"assistant.spec.ts":["assistant"],"theme.spec.ts":["theme"],"decisions.spec.ts":["decisions"],"log.spec.ts":["log"]}`,
				})
			},
			wantError: "usage.spec.ts",
		},
		{
			name: "legacy_screen_to_specs_format_rejected",
			mutate: func(t *testing.T, root string) {
				writeFiles(t, root, map[string]string{
					"web/e2e/owners.json": `{"usage":["usage.spec.ts"]}`,
				})
			},
			wantError: "usage.spec.ts",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeFiles(t, root, baseConsoleFiles())
			tc.mutate(t, root)
			var stdout, stderr bytes.Buffer
			code := runCLI(context.Background(), []string{"-root", root, "--all"}, &stdout, &stderr)
			if code != 1 {
				t.Fatalf("runCLI exit=%d stdout=%q stderr=%q; want exit 1", code, stdout.String(), stderr.String())
			}
			if !strings.Contains(stderr.String(), tc.wantError) {
				t.Fatalf("stderr=%q; want substring %q", stderr.String(), tc.wantError)
			}
		})
	}
}
