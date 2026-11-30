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
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Error(err)
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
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
	j := liveJudge{dir: secretsDir(), read: r.judgeSettings}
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
	testHome(t)
	r, _ := settingsFile(t)
	putSettings(t, r, `{"roles":{"implementer":{"provider":"codex","model":"gpt-6.1-sol","effort":"high"}},"limits":{"max_parallel_tasks":5}}`)
	ctx := context.Background()
	first, version, err := r.reload(ctx)
	if err != nil || version == 0 || first.Roles.Implementer.ContextTokens != 1050000 || first.Limits.MaxParallelTasks != 5 {
		t.Fatal(first, err)
	}
	if s, same, err := r.reload(ctx); same != version || !reflect.DeepEqual(s, first) || err != nil {
		t.Fatal(s, err)
	}
	putSettings(t, r, `{"roles":{"implementer":{"provider":"claude","model":"claude-opus-5-5","effort":"high"}}}`)
	if s, nextVersion, err := r.reload(ctx); err != nil || nextVersion == version || s.Roles.Implementer.Model != "claude-opus-5-5" || s.Roles.Implementer.ContextTokens != 1000000 {
		t.Fatal(s, err)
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
	project, shared := sharedSettingsProject(t, `{"limits":{"max_parallel_tasks":7}}`)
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
		{"own and shared", `{"limits":{"max_parallel_tasks":7}}`, 7},
		// Only the shared file changes.
		{"shared only", `{"limits":{"max_parallel_tasks":9}}`, 9},
		{"unchanged", `{"limits":{"max_parallel_tasks":9}}`, -1},
		{"broken shared file", `{broken`, 0},
		{"rejected again", `{broken`, -1},
		// A named empty or null shared file is a refused version, not an absent one.
		{"empty shared file", "", 0},
		{"null shared file", "null", 0},
		{"shared change after a rejection", `{"limits":{"max_parallel_tasks":3}}`, 3},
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
			if err != nil || version == 0 || done.Limits.MaxParallelTasks != tc.want {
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
	putSettings(t, r, `{"roles":{"implementer":{"provider":"claude","model":"claude-opus-5-5","effort":"high"},"reviewer":{"provider":"codex","model":"gpt-6.1-sol","effort":"high"}}}`)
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
		name          string
		claude, codex bool
		reviewer      bool
	}{
		{"no accounts", false, false, false},
		{"claude login", true, false, false},
		{"reviewer provider login", true, true, true},
		{"reviewer provider logout", true, false, false},
	} {
		t.Run(step.name, func(t *testing.T) {
			connected["claude"], connected["codex"] = step.claude, step.codex
			s, next, err := r.reload(context.Background())
			if err != nil || next <= version || (s.Roles.Implementer.Model != "") != step.claude || (s.Roles.Reviewer.Model != "") != step.reviewer {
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
			for _, provider := range config.CLIProviders {
				want[provider] = true
			}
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

func settingsClients(t *testing.T) func(context.Context, string) (*codex.Client, error) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	t.Cleanup(server.Close)
	return func(_ context.Context, name string) (*codex.Client, error) {
		return codex.NewClient(&codex.Auth{Provider: name, APIKey: "test-key"}, codex.Options{ModelsURL: server.URL}), nil
	}
}

const ignoredTestRoles = `"roles":{"implementer":{"provider":"codex","model":"gpt-6.1-sol","effort":"high"},"reviewer":{"provider":"codex","model":"gpt-6.1-sol","effort":"high"}}`

type ignoredKeyRecord struct {
	File string   `json:"file"`
	Keys []string `json:"keys"`
}

func ignoredKeyRecords(t *testing.T, log *bytes.Buffer) []ignoredKeyRecord {
	t.Helper()
	var records []ignoredKeyRecord
	for _, line := range strings.Split(strings.TrimSpace(log.String()), "\n") {
		if line == "" {
			continue
		}
		var record struct {
			Msg string `json:"msg"`
			ignoredKeyRecord
		}
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatal(err, line)
		}
		if record.Msg == "settings: unknown keys ignored" {
			records = append(records, record.ignoredKeyRecord)
		}
	}
	return records
}

// Ignored settings keys are logged once per file content, never per read or admission.
func caseSettingsIgnoredKeysLogged(t *testing.T) {
	t.Run("home", settingsIgnoredHomeKeys)
	t.Run("project", settingsIgnoredProjectKeys)
}

func settingsIgnoredHomeKeys(t *testing.T) {
	r, log := settingsFile(t)
	first := `{` + ignoredTestRoles + `,"typo":1,"limits":{"extra":2}}`
	var want []ignoredKeyRecord
	for _, step := range []struct {
		name, data string
		broken     bool
		keys       []string
	}{
		{"first read", first, false, []string{"typo", "limits.extra"}},
		{"same bytes", first, false, nil},
		{"other unknown key", `{` + ignoredTestRoles + `,"other":1}`, false, []string{"other"}},
		{"no unknown key", `{` + ignoredTestRoles + `}`, false, nil},
		{"broken file", `{broken`, true, nil},
		{"restored after broken", first, false, []string{"typo", "limits.extra"}},
	} {
		putSettings(t, r, step.data)
		if _, _, err := r.reload(context.Background()); (err != nil) != step.broken {
			t.Fatal(step.name, err)
		}
		if step.keys != nil {
			want = append(want, ignoredKeyRecord{File: settingsPath(), Keys: step.keys})
		}
		if got := ignoredKeyRecords(t, log); !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: warnings=%+v want %+v", step.name, got, want)
		}
	}
}

func writeIgnoredProject(t *testing.T, project string, value int) {
	data, err := json.Marshal(map[string]any{"extra": value, "project": map[string]string{
		"branch": "main", "role_contracts": config.DefaultRoles(project), "harness_contract": config.DefaultHarness(),
	}})
	designOK(t, err)
	writeTestFile(t, projectConfigPath(project), string(data))
}

func settingsIgnoredProjectKeys(t *testing.T) {
	h, _ := newHostFixture(t)
	ctx := contractContext(t)
	log := &bytes.Buffer{}
	h.reader.ignored.logger = slog.New(slog.NewJSONHandler(log, nil))
	writeTestFile(t, settingsPath(), `{`+ignoredTestRoles+`,"homeextra":1}`)
	entry, bad := hostEntry(t, "ignored"), hostEntry(t, "not-repo")
	writeIgnoredProject(t, entry.Path, 1)
	writeIgnoredProject(t, bad.Path, 1)
	hostRegistry(t, entry, bad)
	key := strings.ToLower(entry.Path)
	home := ignoredKeyRecord{File: settingsPath(), Keys: []string{"homeextra"}}
	project := ignoredKeyRecord{File: projectConfigPath(entry.Path), Keys: []string{"extra"}}
	failed := ignoredKeyRecord{File: projectConfigPath(bad.Path), Keys: []string{"extra"}}
	expect := func(step string, want ...ignoredKeyRecord) {
		t.Helper()
		if got := ignoredKeyRecords(t, log); !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: warnings=%+v want %+v", step, got, want)
		}
	}
	designOK(t, h.refresh(ctx))
	expect("first admission", home, project, failed)
	designOK(t, h.refresh(ctx))
	if h.projects[strings.ToLower(bad.Path)] != nil {
		t.Fatal("not-repo project joined")
	}
	expect("failed admission retried", home, project, failed)
	p := h.projects[key]
	if p == nil {
		t.Fatal("project did not join")
	}
	h.leave(key, p)
	awaitSignal(t, p.left)
	delete(h.projects, key)
	designOK(t, h.refresh(ctx))
	again := h.projects[key]
	if again == nil || again == p {
		t.Fatal("project did not enter again")
	}
	expect("reentry with same bytes", home, project, failed)
	writeIgnoredProject(t, entry.Path, 2)
	designOK(t, h.refresh(ctx))
	if again.left == nil {
		t.Fatal("changed project settings did not leave")
	}
	awaitSignal(t, again.left)
	delete(h.projects, key)
	designOK(t, h.refresh(ctx))
	if h.projects[key] == nil {
		t.Fatal("project did not enter with changed settings")
	}
	expect("changed bytes", home, project, failed, project)
}
