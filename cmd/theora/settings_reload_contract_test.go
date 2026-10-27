package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func caseSettingsReloadJudge(t *testing.T) {
	r, log := settingsFile(t)
	var models []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var body struct{ Model string }
		designOK(t, json.NewDecoder(req.Body).Decode(&body))
		models = append(models, body.Model)
		fmt.Fprint(w, `{"answers":{"q":{"noul":0.6}},"usage":{"input_tokens":2}}`)
	}))
	defer srv.Close()
	put := func(model string) {
		putSettings(t, r, fmt.Sprintf(`{"judge":{"provider":"typesafe","model":%q,"url":%q}}`, model, srv.URL))
		_, _, err := r.reload(context.Background())
		designOK(t, err)
	}
	put("first")
	j := liveJudge{dir: settingsDir(), read: r.judgeSettings}
	old, settings := j.Snapshot()
	oldRevision := j.Revision()
	put("second")
	_, _, err := old.Nouls(context.Background(), "s", []codex.JudgeQuestion{{ID: "q"}})
	designOK(t, err)
	_, _, err = j.Nouls(context.Background(), "s", []codex.JudgeQuestion{{ID: "q"}})
	designOK(t, err)
	_, next := j.Snapshot()
	if !reflect.DeepEqual(models, []string{"first", "second"}) || settings.ModelID() != "local:first" || next.ModelID() != "local:second" || oldRevision == j.Revision() || strings.Contains(log.String(), "needs restart") {
		t.Fatal("judge snapshot/reload mismatch", models, settings, next, log.String())
	}
}

func caseSettingsReloadFileVersions(t *testing.T) {
	t.Run("account changes without settings edits", settingsAccountChanges)
	t.Run("account files without settings edits", settingsAccountFiles)
	t.Run("valid version retries rejected provider once", settingsRejectedProvider)
	t.Run("late settings rejections", settingsLateRejections)
	testHome(t)
	r, log := settingsFile(t)
	putSettings(t, r, `{"roles":{"implementer":{"provider":"codex","model":"gpt-6.1-sol","effort":"high","old_window":null}},"limits":{"max_attempts":7}}`)
	ctx := context.Background()
	first, version, err := r.reload(ctx)
	if err != nil || version == 0 || first.Roles.Implementer.ContextTokens != 1050000 || first.Limits.MaxAttempts != 7 {
		t.Fatal(first, err)
	}
	if s, same, err := r.reload(ctx); same != version || !reflect.DeepEqual(s, first) || err != nil {
		t.Fatal(s, err)
	}
	if strings.Count(log.String(), `"msg":"config unknown key"`) != 1 || !strings.Contains(log.String(), `"level":"WARN","msg":"config unknown key","path":"roles.implementer.old_window"`) {
		t.Fatal(log.String())
	}
	putSettings(t, r, `{"roles":{"implementer":{"provider":"claude","model":"claude-opus-5-5","effort":"high"}}}`)
	if s, nextVersion, err := r.reload(ctx); err != nil || nextVersion == version || s.Roles.Implementer.Model != "claude-opus-5-5" || s.Roles.Implementer.ContextTokens != 1000000 {
		t.Fatal(s, err)
	}
}

func settingsLateRejections(t *testing.T) {
	for _, kind := range []string{"http", "failed"} {
		t.Run(kind+" real engine settings", func(t *testing.T) { settingsRealProviderAdmission(t, kind, true) })
		t.Run(kind+" real engine credentials", func(t *testing.T) { settingsRealProviderAdmission(t, kind, false) })
		for _, newFirst := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s new first=%t", kind, newFirst), func(t *testing.T) {
				checkLateAccountRejection(t, true, kind, newFirst)
			})
		}
	}
}

func caseSettingsReloadInvalidJSON(t *testing.T) {
	testHome(t)
	r, _ := settingsFile(t)
	ctx := context.Background()
	putSettings(t, r, `{broken`)
	if s, _, err := r.reload(ctx); err == nil {
		t.Fatal(s, err)
	}
	if s, version, err := r.reload(ctx); version != 0 || err != nil {
		t.Fatal(s, err)
	}
	putSettings(t, r, `{}`)
	if s, version, err := r.reload(ctx); version == 0 || err != nil {
		t.Fatal(s, err)
	}
}

func caseSettingsReloadSingleRead(t *testing.T) {
	testHome(t)
	r, _ := settingsFile(t)
	putSettings(t, r, `{"roles":{"implementer":{"provider":"claude","model":"claude-opus-5-5","effort":"high"}}}`)
	r.afterRead = func() {
		putSettings(t, r, `{"roles":{"implementer":{"provider":"codex","model":"gpt-6.1-sol","effort":"high"}}}`)
	}
	s, _, err := r.reload(context.Background())
	if err != nil || reflect.DeepEqual(s, engine.Settings{}) || s.Roles.Implementer.Model != "claude-opus-5-5" {
		t.Fatal(s, err)
	}
	r.afterRead = nil
	s, _, err = r.reload(context.Background())
	if err != nil || reflect.DeepEqual(s, engine.Settings{}) || s.Roles.Implementer.Model != "gpt-6.1-sol" {
		t.Fatal(s, err)
	}
	if err := os.Remove(r.path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(r.path, 0700); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if s, _, err := r.reload(context.Background()); err == nil {
			t.Fatal(s, err)
		}
	}
	if err := os.Remove(r.path); err != nil {
		t.Fatal(err)
	}
	putSettings(t, r, `{}`)
	if s, version, err := r.reload(context.Background()); version == 0 || err != nil {
		t.Fatal(s, err)
	}
}

func putSettings(t *testing.T, r *settingsReader, data string) {
	writeTestFile(t, settingsPath(), data)
	if _, err := os.Stat(r.path); os.IsNotExist(err) {
		writeTestFile(t, r.path, `{}`)
	}
}

// A shared-file-only change counts, and the merged limits are what the next run receives (§11.6).
func caseSettingsReloadSharedFile(t *testing.T) {
	testHome(t)
	project, shared := sharedSettingsProject(t, `{"limits":{"max_attempts":7}}`)
	r := sharedSettingsReader(t, project)
	ctx := context.Background()
	var last engine.Settings
	var lastVersion uint64
	own := readFileString(t, projectConfigPath(project))
	for _, tc := range []struct {
		name, sharedFile string
		// 0 rejects the version; -1 means the pair did not change.
		want int
	}{
		{"own and shared", `{"limits":{"max_attempts":7}}`, 7},
		// Only the shared file changes.
		{"shared only", `{"limits":{"max_attempts":9}}`, 9},
		{"unchanged", `{"limits":{"max_attempts":9}}`, -1},
		{"broken shared file", `{broken`, 0},
		{"rejected again", `{broken`, -1},
		// A named empty or null shared file is a refused version, not an absent one.
		{"empty shared file", "", 0},
		{"null shared file", "null", 0},
		{"shared change after a rejection", `{"limits":{"max_attempts":3}}`, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeTestFile(t, filepath.Join(shared, "theora.json"), tc.sharedFile)
			done, version, err := r.reload(ctx)
			if tc.want < 0 {
				if version != lastVersion || !reflect.DeepEqual(done, last) || err != nil {
					t.Fatal("unchanged version was a change", done, err)
				}
				return
			}
			if tc.want == 0 {
				if version != lastVersion || !reflect.DeepEqual(done, last) || err == nil {
					t.Fatal("broken shared file passed", done, err)
				}
				return
			}
			if err != nil || version == 0 || done.Limits.MaxAttempts != tc.want {
				t.Fatal(done, err)
			}
			last, lastVersion = done, version
		})
	}
	if readFileString(t, projectConfigPath(project)) != own {
		t.Fatal("the reload rewrote the own file")
	}
}

// The own file names the shared directory, so a change here is the shared file's.
func sharedSettingsReader(t *testing.T, project string) *settingsReader {
	return newSettingsReader(quietLogger(), func(context.Context, string) (*codex.Client, error) {
		return nil, codex.ErrNotLoggedIn
	})
}

// Keys outside project live only in the shared file.
func sharedSettingsProject(t *testing.T, sharedData string) (project, shared string) {
	testHome(t)
	project, shared = t.TempDir(), settingsDir()
	writeTestFile(t, filepath.Join(shared, "theora.json"), sharedData)
	own, err := json.Marshal(map[string]any{"project": map[string]string{
		"branch":           "main",
		"role_contracts":   config.DefaultRoles(project),
		"harness_contract": config.DefaultHarness(),
	}})
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, projectConfigPath(project), string(own))
	return project, shared
}

func settingsFile(t *testing.T) (*settingsReader, *bytes.Buffer) {
	testHome(t)
	path := projectConfigPath(t.TempDir())
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, settingsPath(), `{"roles":{"implementer":{"provider":"codex","model":"gpt-6.1-sol","effort":"high"},"reviewer":{"provider":"codex","model":"gpt-6.1-sol","effort":"high"}}}`)
	if err := os.WriteFile(path, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	log := &bytes.Buffer{}
	r := newSettingsReader(slog.New(slog.NewJSONHandler(log, nil)), settingsClients(t))
	return r, log
}

func settingsAccountChanges(t *testing.T) {
	testHome(t)
	r, _ := settingsFile(t)
	putSettings(t, r, `{"roles":{"implementer":{"provider":"claude","model":"claude-opus-5-5","effort":"high"},"reviewer":{"provider":"claude","model":"claude-opus-5-5","effort":"high"},"briefer":{"provider":"codex","model":"gpt-6.1-sol","effort":"high"}}}`)
	original := readFileString(t, r.path)
	client := settingsClients(t)
	connected := map[string]bool{}
	r.client = func(ctx context.Context, name string) (*codex.Client, error) {
		if !connected[name] {
			return nil, codex.ErrNotLoggedIn
		}
		return client(ctx, name)
	}
	var version uint64
	for _, step := range []struct {
		name           string
		claude, codex  bool
		missingBriefer bool
	}{
		{"no accounts", false, false, true},
		{"claude login", true, false, true},
		{"briefer provider login", true, true, false},
		{"briefer provider logout", true, false, true},
	} {
		t.Run(step.name, func(t *testing.T) {
			connected["claude"], connected["codex"] = step.claude, step.codex
			s, next, err := r.reload(context.Background())
			if err != nil || next <= version || (s.Roles.Maestro.Model != "") != step.claude || (s.Roles.Briefer.Model == "") != step.missingBriefer {
				t.Fatal("account change did not update roles", s.Roles, next, version, err)
			}
			version = next
			if _, same, err := r.reload(context.Background()); err != nil || same != version {
				t.Fatal("unchanged provider set changed the version", same, version, err)
			}
		})
	}
	if readFileString(t, r.path) != original {
		t.Fatal("account changes rewrote settings")
	}
}

func settingsAccountFiles(t *testing.T) {
	testHome(t)
	p := newFileProvider(t.TempDir(), quietLogger())
	catalog := settingsClients(t)
	r := newSettingsReader(quietLogger(), func(ctx context.Context, name string) (*codex.Client, error) {
		if _, err := p.client(ctx, name); err != nil {
			return nil, err
		}
		return catalog(ctx, name)
	})
	putSettings(t, r, `{"roles":{"implementer":{"provider":"claude","model":"claude-opus-5-5","effort":"high"}}}`)
	original := readFileString(t, r.path)
	writeTestFile(t, filepath.Join(p.dir, "claude-auth.json"), `{broken`)
	second := filepath.Join(p.dir, "claude-auth-2.json")
	var version uint64
	for _, step := range []struct {
		name              string
		connected, change bool
	}{
		{"all files invalid", false, true},
		{"valid second account", true, true},
		{"same connected provider set", true, false},
		{"valid account removed", false, true},
		{"valid account restored", true, true},
	} {
		t.Run(step.name, func(t *testing.T) {
			if step.connected {
				writeTestFile(t, second, `{"provider":"claude","api_key":"test-key"}`)
			} else if err := os.Remove(second); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			s, next, err := r.reload(t.Context())
			if err != nil || (s.Roles.Implementer.Provider == "claude") != step.connected || (next > version) != step.change {
				t.Fatal("account files did not determine the applied version", s.Roles, next, version, err)
			}
			want := map[string]bool{}
			if step.connected {
				want["claude"] = true
			}
			if !reflect.DeepEqual(r.providers, want) {
				t.Fatal("provider set did not follow valid account files", r.providers, want)
			}
			version = next
		})
	}
	if readFileString(t, r.path) != original {
		t.Fatal("account files rewrote settings")
	}
}

func settingsRejectedProvider(t *testing.T) {
	p, calls := rejectingProvider(t)
	r := newSettingsReader(quietLogger(), p.client)
	r.accept = p.applySettings
	valid := `{"roles":{"implementer":{"provider":"codex","model":"gpt-6.1-sol","effort":"high"}}}`
	putSettings(t, r, valid)
	first, version, err := r.reload(t.Context())
	if err != nil || version == 0 || first.Roles.Implementer.Provider != "codex" {
		t.Fatal(first, version, err)
	}
	assertRequestRejected(t, p)
	for _, tc := range []struct {
		name, data string
		invalid    bool
	}{
		{"same version wake", valid, false},
		{"invalid json", `{broken`, true},
		{"invalid json again", `{broken`, false},
		{"invalid role", `{"roles":{"implementer":{"provider":"codex","model":"unknown-window","effort":"high"}}}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			putSettings(t, r, tc.data)
			s, same, err := r.reload(t.Context())
			if (err != nil) != tc.invalid || same != version || !reflect.DeepEqual(s, first) {
				t.Fatal("rejection changed the admitted version", s, same, err)
			}
			assertRequestRejected(t, p)
			assertAccountCalls(t, *calls, []string{"codex", "codex-2"})
		})
	}
	putSettings(t, r, `{"roles":{"implementer":{"provider":"codex","model":"gpt-6.1-sol","effort":"medium"}}}`)
	s, next, err := r.reload(t.Context())
	if err != nil || next <= version || s.Roles.Implementer.Provider != "codex" {
		t.Fatal("valid settings did not keep the connected provider", s, next, err)
	}
	assertRequestRejected(t, p)
	assertAccountCalls(t, *calls, []string{"codex", "codex-2", "codex", "codex-2"})
	if s, same, err := r.reload(t.Context()); err != nil || same != next || s.Roles.Implementer.Provider != "codex" {
		t.Fatal("request rejection changed the provider set/version", s, same, next, err)
	}
	assertRequestRejected(t, p)
	assertAccountCalls(t, *calls, []string{"codex", "codex-2", "codex", "codex-2"})
}

func settingsClients(t *testing.T) func(context.Context, string) (*codex.Client, error) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	t.Cleanup(server.Close)
	return func(_ context.Context, name string) (*codex.Client, error) {
		return codex.NewClient(&codex.Auth{Provider: name, APIKey: "test-key"}, codex.Options{ModelsURL: server.URL}), nil
	}
}
