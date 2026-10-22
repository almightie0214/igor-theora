package main

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func caseSettingsReloadFileVersions(t *testing.T) {
	t.Parallel()
	r, log := settingsFile(t)
	putSettings(t, r, `{"roles":{"implementer":{"model":"gpt-6.1-sol","old_window":null}},"limits":{"max_attempts":7}}`)
	ctx := context.Background()
	first, err := r.reload(ctx)
	if err != nil || first == nil || first.Roles.Implementer.ContextTokens != 1050000 || first.Limits.MaxAttempts != 7 {
		t.Fatal(first, err)
	}
	if s, err := r.reload(ctx); s != nil || err != nil {
		t.Fatal(s, err)
	}
	if strings.Count(log.String(), `"msg":"config unknown key"`) != 1 || !strings.Contains(log.String(), `"level":"WARN","msg":"config unknown key","path":"roles.implementer.old_window"`) {
		t.Fatal(log.String())
	}
	putSettings(t, r, `{"roles":{"implementer":{"provider":"claude","model":"claude-opus-5-5"}}}`)
	if s, err := r.reload(ctx); err != nil || s == nil || s.Roles.Implementer.Model != "claude-opus-5-5" || s.Roles.Implementer.ContextTokens != 1000000 {
		t.Fatal(s, err)
	}
}

func caseSettingsReloadInvalidJSON(t *testing.T) {
	t.Parallel()
	r, _ := settingsFile(t)
	ctx := context.Background()
	putSettings(t, r, `{broken`)
	if s, err := r.reload(ctx); s != nil || err == nil {
		t.Fatal(s, err)
	}
	if s, err := r.reload(ctx); s != nil || err != nil {
		t.Fatal(s, err)
	}
	putSettings(t, r, `{}`)
	if s, err := r.reload(ctx); s == nil || err != nil {
		t.Fatal(s, err)
	}
}

func caseSettingsReloadSingleRead(t *testing.T) {
	t.Parallel()
	r, _ := settingsFile(t)
	putSettings(t, r, `{"roles":{"implementer":{"provider":"claude","model":"claude-opus-5-5"}}}`)
	r.afterRead = func() { putSettings(t, r, `{"roles":{"implementer":{"model":"gpt-6.1-sol"}}}`) }
	s, err := r.reload(context.Background())
	if err != nil || s == nil || s.Roles.Implementer.Model != "claude-opus-5-5" {
		t.Fatal(s, err)
	}
	r.afterRead = nil
	s, err = r.reload(context.Background())
	if err != nil || s == nil || s.Roles.Implementer.Model != "gpt-6.1-sol" {
		t.Fatal(s, err)
	}
	if err := os.Remove(r.path); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if s, err := r.reload(context.Background()); s != nil || err == nil {
			t.Fatal(s, err)
		}
	}
	putSettings(t, r, `{}`)
	if s, err := r.reload(context.Background()); s == nil || err != nil {
		t.Fatal(s, err)
	}
}

func putSettings(t *testing.T, r *settingsReader, data string) {
	if err := os.WriteFile(r.path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

// caseSettingsReloadSharedFile checks a project naming a settings directory
// reports a change when only the shared file changes, and that the merged
// result is what the next run receives (§4).
func caseSettingsReloadSharedFile(t *testing.T) {
	t.Parallel()
	project, shared := sharedSettingsProject(t, `{"limits":{"max_attempts":7}}`)
	r := sharedSettingsReader(t, project)
	ctx := context.Background()
	own := readFileString(t, projectConfigPath(project))
	for _, tc := range []struct {
		name, sharedFile string
		// want is the reloaded max_attempts; 0 rejects the version and -1
		// means the pair did not change at all.
		want int
	}{
		{"own and shared", `{"limits":{"max_attempts":7}}`, 7},
		// The own file does not change here: only the shared file does.
		{"shared only", `{"limits":{"max_attempts":9}}`, 9},
		{"unchanged", `{"limits":{"max_attempts":9}}`, -1},
		{"broken shared file", `{broken`, 0},
		{"rejected again", `{broken`, -1},
		// A named but empty or null shared file is a refused version, not an
		// absent one: the last good limits must stay.
		{"empty shared file", "", 0},
		{"null shared file", "null", 0},
		{"shared change after a rejection", `{"limits":{"max_attempts":3}}`, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeTestFile(t, filepath.Join(shared, "theora.json"), tc.sharedFile)
			done, err := r.reload(ctx)
			if tc.want < 0 {
				if done != nil || err != nil {
					t.Fatal("unchanged version was a change", done, err)
				}
				return
			}
			if tc.want == 0 {
				if done != nil || err == nil {
					t.Fatal("broken shared file passed", done, err)
				}
				return
			}
			if err != nil || done == nil || done.Limits.MaxAttempts != tc.want {
				t.Fatal(done, err)
			}
		})
	}
	if readFileString(t, projectConfigPath(project)) != own {
		t.Fatal("the reload rewrote the own file")
	}
}

// sharedSettingsReader is a reader over the project whose own file names the
// shared settings directory, so its changes are the shared file's.
func sharedSettingsReader(t *testing.T, project string) *settingsReader {
	cfg, err := config.Load(projectConfigPath(project))
	if err != nil {
		t.Fatal(err)
	}
	return newSettingsReader(cfg, quietLogger(), func(context.Context, string) (*codex.Client, error) {
		return nil, codex.ErrNotLoggedIn
	})
}

// sharedSettingsProject writes an own file naming a settings directory and the
// shared file it names, where every key outside project lives.
func sharedSettingsProject(t *testing.T, sharedData string) (project, shared string) {
	project, shared = t.TempDir(), t.TempDir()
	writeTestFile(t, filepath.Join(shared, "theora.json"), sharedData)
	own, err := json.Marshal(map[string]any{"project": map[string]string{
		"branch":           "main",
		"role_contracts":   config.DefaultRoles(project),
		"harness_contract": config.DefaultHarness(),
		"settings":         shared,
	}})
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, projectConfigPath(project), string(own))
	return project, shared
}

func settingsFile(t *testing.T) (*settingsReader, *bytes.Buffer) {
	path := filepath.Join(t.TempDir(), ".theora", "config", "theora.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	log := &bytes.Buffer{}
	r := newSettingsReader(cfg, slog.New(slog.NewJSONHandler(log, nil)), func(context.Context, string) (*codex.Client, error) { return nil, codex.ErrNotLoggedIn })
	return r, log
}
