package main

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestRoleConfiguration(t *testing.T) {
	testHome(t)
	t.Run("account availability", roleAccounts)
	t.Run("account files", roleAccountFiles)
	t.Run("comparison arms without accounts", roleCompareAccounts)
	for _, raw := range []string{
		`{}`,
		`{"roles":{"checker":[{"provider":"hive","model":"check-model","effort":"high"},{"provider":"codex","model":"gpt-6.1-sol","effort":"low"}]}}`,
	} {
		cfg, err := config.Parse(filepath.Join(t.TempDir(), "theora.json"), []byte(raw))
		designOK(t, err)
		roles, err := runRoles(context.Background(), cfg.Roles, cfg.Models, map[string]bool{"hive": true, "codex": true}, func(provider string) (map[string]int, error) {
			if provider == "hive" {
				return map[string]int{"check-model": 50000}, nil
			}
			return nil, nil
		}, quietLogger())
		designOK(t, err)
		want := engine.Role{}
		if cfg.Roles.Checker.Provider != "" {
			want = engine.Role{Provider: "hive", Model: "check-model", Effort: "high", ContextTokens: 50000,
				Fallback: []codex.Target{{Provider: "codex", Model: "gpt-6.1-sol", Effort: "low", ContextTokens: 1050000}}}
		}
		if !reflect.DeepEqual(roles.Checker, want) {
			t.Fatalf("checker = %+v; want %+v", roles.Checker, want)
		}
	}
	t.Run("contract source", func(t *testing.T) {
		project := t.TempDir()
		writeTestFile(t, filepath.Join(project, ".theora", "roles", "checker", "agent.md"), "project checker")
		harness := filepath.Join(t.TempDir(), "AGENTS.md")
		writeTestFile(t, harness, "harness")
		var logs bytes.Buffer
		designOK(t, logContractSources(config.Project{Path: project, RoleContracts: config.DefaultRoles(project), HarnessContract: harness}, slog.New(slog.NewJSONHandler(&logs, nil))))
		var record map[string]any
		designOK(t, json.Unmarshal(logs.Bytes(), &record))
		if record["checker"] != "project" {
			t.Fatalf("checker contract source = %v", record)
		}
	})
}

func roleAccounts(t *testing.T) {
	testHome(t)
	p := newFileProvider(t.TempDir(), quietLogger())
	ctx := context.Background()
	available := roleProviders(ctx, p.client)
	role := roleChain([]config.Role{{Provider: "codex", Model: "unknown", Effort: "high"}, {Provider: "claude", Model: "claude-opus-5-5", Effort: "high"}})
	for _, connected := range []bool{false, true} {
		if connected {
			writeTestFile(t, filepath.Join(p.dir, "claude-auth.json"), `{"provider":"claude","api_key":"test-key"}`)
			available = roleProviders(ctx, p.client)
		}
		roles, err := runRoles(ctx, config.Roles{Implementer: role, Librarian: role}, config.Models{}, available, failedCatalog, quietLogger())
		designOK(t, err)
		want := engine.Role{}
		if connected {
			want = engine.Role{Provider: "claude", Model: "claude-opus-5-5", Effort: "high", ContextTokens: 1000000}
		}
		if !reflect.DeepEqual(roles.Implementer, want) || !reflect.DeepEqual(roles.Librarian, want) {
			t.Fatal("account filtering", roles, want)
		}
	}
}

func roleAccountFiles(t *testing.T) {
	for _, tc := range []struct {
		name, first, second string
		readFailure, want   bool
	}{
		{"bad JSON before connected", `{broken`, `{"provider":"claude","api_key":"test-key"}`, false, true},
		{"missing credentials before connected", `{"provider":"claude"}`, `{"provider":"claude","api_key":"test-key"}`, false, true},
		{"read error before connected", `{}`, `{"provider":"claude","api_key":"test-key"}`, true, true},
		{"all invalid", `{broken`, `{"provider":"claude"}`, false, false},
		{"rejected connected account", `{"provider":"claude","api_key":"test-key"}`, `{broken`, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testHome(t)
			p := newFileProvider(t.TempDir(), quietLogger())
			writeTestFile(t, filepath.Join(p.dir, "claude-auth.json"), tc.first)
			writeTestFile(t, filepath.Join(p.dir, "claude-auth-2.json"), tc.second)
			if tc.readFailure {
				p.files["claude"].path = t.TempDir()
			}
			p.state.Accounts["claude"] = accountState{State: "rejected", Reason: "request rejected"}
			p.state.Accounts["claude-2"] = accountState{State: "exhausted", Reason: "credit: empty", Until: p.now().Add(time.Hour).UTC().Format(time.RFC3339)}
			before := mustJSON(t, p.state)
			available := roleProviders(t.Context(), p.client)
			role := config.Role{Provider: "claude", Model: "claude-opus-5-5", Effort: "high"}
			roles, err := runRoles(t.Context(), config.Roles{Implementer: role}, config.Models{}, available, failedCatalog, quietLogger())
			designOK(t, err)
			if available["claude"] != tc.want || (roles.Implementer.Provider == "claude") != tc.want {
				t.Fatal("connected account hidden by first file", available, roles.Implementer)
			}
			if !bytes.Equal(before, mustJSON(t, p.state)) {
				t.Fatal("setup check changed request state", p.state)
			}
		})
	}
}

func roleCompareAccounts(t *testing.T) {
	testHome(t)
	_, s, cfg := compareFixture(t)
	var plan map[string]any
	designOK(t, json.Unmarshal(comparePlanJSON("accountless", "a", "b"), &plan))
	cfg.Roles.Reviewer = config.Role{Provider: "codex", Model: "gpt-6.1-sol", Effort: "high"}
	plan["grader"] = []config.Role{{Provider: "xai", Model: "grok-4.7", Effort: "high"}}
	plan["arms"] = map[string]any{
		"a": map[string]any{"implementer": []config.Role{{Provider: "claude", Model: "claude-opus-5-5", Effort: "high"}}},
		"b": map[string]any{"implementer": []config.Role{{Provider: "codex", Model: "gpt-6.1-sol", Effort: "high"}}},
	}
	catalog := func(role config.Role) (map[string]map[string]int, error) {
		return runRoleCatalog(context.Background(), config.Roles{Implementer: role}, config.Models{}, failedCatalog, quietLogger())
	}
	code, err := addCompare(context.Background(), s, mustJSON(t, plan), cfg, &bytes.Buffer{}, "127.0.0.1:0", catalog, quietLogger())
	if code != 0 || err != nil {
		t.Fatal("accountless comparison failed", code, err)
	}
	tasks, err := s.Tasks(context.Background(), "theora-compare-accountless")
	designOK(t, err)
	if len(tasks) != 4 {
		t.Fatal("comparison dropped accountless arms", tasks)
	}
	for _, task := range tasks {
		var meta compareTaskMeta
		designOK(t, json.Unmarshal([]byte(task.Compare), &meta))
		want := map[string]string{"a": "claude-opus-5-5", "b": "gpt-6.1-sol"}[meta.Arm]
		if meta.Role.Model != want || meta.Role.ContextTokens == 0 || meta.Reviewer.Model != "gpt-6.1-sol" || meta.Grader.Model != "grok-4.7" {
			t.Fatal("comparison did not freeze accountless models", meta)
		}
	}
}

type judgeScreenState struct {
	mode, provider, model, url, name, status string
	ready, enabled, key                      bool
	unused                                   int
}

func caseJudgeScreenWrites(t *testing.T) {
	var other projectEntry
	f, first := newJudgeScreenFor(t, false, true, func(f *judgeAvailabilityFixture) {
		other = hostEntry(t, "other")
		hostRegistry(t, projectEntry{Name: "screen", Path: f.project}, other)
		seedJudgeScreenUsage(t, f.store)
		s, err := store.Open(filepath.Join(other.Path, ".theora", "data", "core.sqlite3"))
		designOK(t, err)
		seedJudgeScreenUsage(t, s)
		designOK(t, s.Close())
	})
	checkJudgeScreenBase(t, first, true)
	second := newJudgeScreenPeer(t, f, first, other.Path)
	checkJudgeScreenBase(t, second, true)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if r.Method != http.MethodGet || auth != "Bearer good-key" && auth != "Bearer second-key" {
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	defer server.Close()
	first.control.judgeModels = server.URL
	checkJudgeInvalidWrites(t, first, second)
	checkJudgeSelectionWrites(t, f, first, second)
	checkJudgeKeyWrites(t, f, first, second)
}

func caseJudgeUsageNoAvailability(t *testing.T) {
	testHome(t)
	a, sa := projectStore(t)
	b, sb := projectStore(t)
	seedTask(t, sa)
	seedTask(t, sb)
	run := seedRun(t, sb, "implement", 1)
	writeConsoleSourceRegistry(t, projectHome(t), []projectEntry{{Path: a}, {Path: b}})
	writeTestFile(t, settingsPath(), `{"judge":{"provider":"codex","model":"cheap-model"}}`)
	settings := projectJudge(a)
	port, err := openWakePort("127.0.0.1:0")
	designOK(t, err)
	var calls atomic.Int32
	port.judge = func() judgeReading {
		calls.Add(1)
		ready := true
		return judgeReading{Ready: &ready, Identity: judgeIdentity(settings, "")}
	}
	go port.serve(func() {})
	t.Cleanup(port.close)
	remove, err := publishExecutionEndpoint(port)
	designOK(t, err)
	t.Cleanup(func() { designOK(t, remove()) })
	signals := screenSignals(t.Context(), a)
	sources := consoleProjectSources(a).Sources
	first := openScreen(t, signals, a, "")
	second := openScreen(t, signals, a, "?project="+sources[1].ID)
	for _, events := range []<-chan screenWire{first, second} {
		nextScreen(t, events)
	}
	before := calls.Load()
	if before == 0 {
		t.Fatal("base did not query chat judge availability")
	}
	for _, project := range []string{a, b} {
		db := compareDB(t, project)
		compareSQL(t, db, "UPDATE tasks SET title='Must stay unread' WHERE goal_id='g'")
	}
	designOK(t, sb.AppendEvent(t.Context(), run, "model_response", `{"Provider":"codex","Model":"cheap-model","Usage":{"Input":17,"Known":{"Input":true}}}`, time.Now()))
	signals.hub.incoming(b, []string{"usage"})
	for i, events := range []<-chan screenWire{first, second} {
		batch := screenBatch(t, events)
		for _, message := range batch {
			if message.event == "rows" {
				t.Fatal("non-judge usage rebuilt the board", message)
			}
		}
		want := []any{"usage.pc"}
		if i == 1 {
			want = []any{"usage"}
		}
		compareEqual(t, screenFind(t, batch, "tables").data["tables"], want)
	}
	compareEqual(t, calls.Load(), before)
}

func checkJudgeInvalidWrites(t *testing.T, first, second *judgeScreenProbe) {
	for _, tc := range []struct{ path, body string }{
		{"/judge/enabled", `{}`}, {"/judge/delete", `{"enabled":true}`}, {"/judge/key", `{"key":"bad key"}`},
	} {
		before := second.count.Load()
		postJudgeSetting(t, first, tc.path, tc.body, 400, false)
		second.noDirectChange(t, before)
	}
}

func seedJudgeScreenUsage(t *testing.T, s *store.Store) {
	designOK(t, s.AddJudgeCall(contractContext(t), store.JudgeCall{At: time.Now(), Purpose: "lessons", Provider: "codex", Model: "cheap-model", Input: new(int64(1))}))
}

func judgeWriteBody(t *testing.T, project, mode, provider, model string) string {
	settings, err := consoleSettings(project)
	designOK(t, err)
	return string(mustJSON(t, consoleRow{"mode": mode, "provider": provider, "model": model, "revision": settings["revision"]}))
}

func checkJudgeSelectionWrites(t *testing.T, f *judgeAvailabilityFixture, first, second *judgeScreenProbe) {
	secondCount := second.count.Load()
	postJudgeSetting(t, first, "/judge/enabled", `{"enabled":true}`, 200, false)
	second.noDirectChange(t, secondCount)
	before := judgeWriteBody(t, f.project, "chat", "codex", "cheap-model")
	secondCount = second.count.Load()
	postJudgeSetting(t, first, "/judge/settings", before, 200, false)
	second.noDirectChange(t, secondCount)
	after := judgeWriteBody(t, f.project, "chat", "codex", "cheap-model")
	if before == after {
		t.Fatal("fixture did not change raw revision during semantic no-op")
	}
	secondCount = second.count.Load()
	postJudgeSetting(t, first, "/judge/settings", before, 409, false)
	second.noDirectChange(t, secondCount)
	secondCount = second.count.Load()
	postJudgeSetting(t, first, "/judge/settings", judgeWriteBody(t, f.project, "chat", "codex", ""), 400, false)
	second.noDirectChange(t, secondCount)
	chat := judgeScreenState{"chat", "codex", "other-model", "", "codex other-model", "정상", true, true, false, 3}
	judgeWriteBoth(t, f, first, second, "/judge/settings", judgeWriteBody(t, f.project, "chat", "codex", "other-model"), chat)
	chat.status, chat.ready, chat.enabled, chat.unused = "꺼짐", false, false, 6
	judgeWriteBoth(t, f, first, second, "/judge/enabled", `{"enabled":false}`, chat)
	secondCount = second.count.Load()
	postJudgeSetting(t, first, "/judge/enabled", `{"enabled":false}`, 200, false)
	second.noDirectChange(t, secondCount)
	chat.status, chat.ready, chat.enabled, chat.unused = "정상", true, true, 3
	judgeWriteBoth(t, f, first, second, "/judge/enabled", `{"enabled":true}`, chat)
	checkJudgeSaveAfterReadFailure(t, f, first, second)
}

func checkJudgeSaveAfterReadFailure(t *testing.T, f *judgeAvailabilityFixture, first, second *judgeScreenProbe) {
	body := judgeWriteBody(t, f.project, "chat", "codex", "after-error")
	path := runtimePath(first.root, "execution.json")
	original, err := os.ReadFile(path)
	designOK(t, err)
	bad := newConsoleControl(contractContext(t), f.project, "", first.control.signals)
	bad.wakeEngine = func(string, string) { writeTestFile(t, path, "{broken") }
	handler := uiHandlerControl(f.store, f.project, "127.0.0.1:1234", "", first.control.signals, bad)
	first.source.read <- struct{}{}
	second.source.read <- struct{}{}
	locked := true
	defer func() {
		if locked {
			awaitSignal(t, first.source.read)
			awaitSignal(t, second.source.read)
		}
	}()
	firstCount, secondCount := first.count.Load(), second.count.Load()
	out := consolePost(handler, "/judge/settings", body)
	designOK(t, os.WriteFile(path, original, 0600))
	awaitSignal(t, first.source.read)
	awaitSignal(t, second.source.read)
	locked = false
	if out.Code != 500 || !strings.Contains(out.Body.String(), "judge availability endpoint") {
		t.Fatal("availability observation did not fail the response", out.Code, out.Body)
	}
	first.directChange(t, firstCount)
	second.directChange(t, secondCount)
	want := judgeScreenState{"chat", "codex", "after-error", "", "codex after-error", "정상", true, true, false, 3}
	checkJudgeWriteBoth(t, f, first, second, want)
}

func checkJudgeKeyWrites(t *testing.T, f *judgeAvailabilityFixture, first, second *judgeScreenProbe) {
	secondCount := second.count.Load()
	postJudgeSetting(t, first, "/judge/key", `{"key":"good-key"}`, 200, true)
	second.directChange(t, secondCount)
	checkJudgeTables(t, first, []any{"login"})
	checkJudgeTables(t, second, []any{"login"})
	checkJudgeCard(t, f, first, judgeScreenState{"chat", "codex", "after-error", "", "", "", true, true, true, 3})
	writeTestFile(t, settingsFileIn("typesafe-auth.json"), `{"api_key":"good-key","extra":"ignored"}`)
	secondCount = second.count.Load()
	postJudgeSetting(t, first, "/judge/key", `{"key":"good-key"}`, 200, false)
	second.noDirectChange(t, secondCount)
	secondCount = second.count.Load()
	postJudgeSetting(t, first, "/judge/key", `{"key":"bad-key"}`, 400, false)
	second.noDirectChange(t, secondCount)
	secondCount = second.count.Load()
	postJudgeSetting(t, first, "/judge/delete", `{}`, 200, true)
	second.directChange(t, secondCount)
	checkJudgeTables(t, first, []any{"login"})
	checkJudgeTables(t, second, []any{"login"})
	secondCount = second.count.Load()
	postJudgeSetting(t, first, "/judge/delete", `{}`, 200, false)
	second.noDirectChange(t, secondCount)
	writeTestFile(t, settingsFileIn("typesafe-auth.json"), `{"api_key":""}`)
	secondCount = second.count.Load()
	postJudgeSetting(t, first, "/judge/delete", `{}`, 200, false)
	second.noDirectChange(t, secondCount)
	jev := judgeScreenState{"jev", "typesafe", "jev-preview", "", "Jev (TypeSafe)", "키 없음", false, true, false, 6}
	judgeWriteBoth(t, f, first, second, "/judge/settings", judgeWriteBody(t, f.project, "jev", "", ""), jev)
	jev.status, jev.ready, jev.key, jev.unused = "정상", true, true, 0
	judgeWriteBoth(t, f, first, second, "/judge/key", `{"key":"good-key"}`, jev)
	checkJudgeKeyRotation(t, f, first, second, jev)
	jev.status, jev.ready, jev.key, jev.unused = "키 없음", false, false, 6
	judgeWriteBoth(t, f, first, second, "/judge/delete", `{}`, jev)
	settings, err := consoleSettings(f.project)
	designOK(t, err)
	url := "http://127.0.0.1:8000/v1/systemone"
	body := string(mustJSON(t, consoleRow{"mode": "local", "model": "laya", "url": url, "revision": settings["revision"]}))
	local := judgeScreenState{"local", "typesafe", "laya", url, "로컬 서버 laya", "정상", true, true, false, 3}
	judgeWriteBoth(t, f, first, second, "/judge/settings", body, local)
	settings, err = consoleSettings(f.project)
	designOK(t, err)
	local.url = "http://127.0.0.1:9000/v1/systemone"
	body = string(mustJSON(t, consoleRow{"mode": "local", "model": "laya", "url": local.url, "revision": settings["revision"]}))
	secondCount = second.count.Load()
	postJudgeSetting(t, first, "/judge/settings", body, 200, true)
	second.directChange(t, secondCount)
	checkJudgeTables(t, first, []any{"login"})
	checkJudgeTables(t, second, []any{"login"})
	checkJudgeCard(t, f, first, local)
	checkJudgeCard(t, f, second, local)
	checkJudgeWriteFailures(t, f, first, second)
}

func checkJudgeKeyRotation(t *testing.T, f *judgeAvailabilityFixture, first, second *judgeScreenProbe, want judgeScreenState) {
	judge := liveJudge{dir: settingsDir(), settings: &config.Judge{Provider: "typesafe", Model: "jev-preview"}}
	revision := judge.Revision()
	before := second.count.Load()
	postJudgeSetting(t, first, "/judge/key", `{"key":"second-key"}`, 200, true)
	second.directChange(t, before)
	checkJudgeTables(t, first, []any{"login"})
	checkJudgeTables(t, second, []any{"login"})
	checkJudgeCard(t, f, first, want)
	checkJudgeCard(t, f, second, want)
	if readJudgeKey(settingsDir()) != "second-key" || judge.Revision() == revision {
		t.Fatal("key rotation did not update the active identity")
	}
}

func checkJudgeWriteFailures(t *testing.T, f *judgeAvailabilityFixture, first, second *judgeScreenProbe) {
	key := settingsFileIn("typesafe-auth.json")
	designOK(t, os.Mkdir(key, 0700))
	writeTestFile(t, filepath.Join(key, "block"), "unchanged")
	for _, tc := range []struct{ path, body string }{{"/judge/key", `{"key":"good-key"}`}, {"/judge/delete", `{}`}} {
		before := second.count.Load()
		postJudgeSetting(t, first, tc.path, tc.body, 500, false)
		second.noDirectChange(t, before)
	}
	toggle := settingsFileIn("judge.json")
	designOK(t, os.Remove(toggle))
	designOK(t, os.Mkdir(toggle, 0700))
	before := second.count.Load()
	postJudgeSetting(t, first, "/judge/enabled", `{"enabled":false}`, 500, false)
	second.noDirectChange(t, before)
	body := judgeWriteBody(t, f.project, "chat", "codex", "after-error")
	path := settingsPath()
	designOK(t, os.Remove(path))
	designOK(t, os.Mkdir(path, 0700))
	before = second.count.Load()
	postJudgeSetting(t, first, "/judge/settings", body, 500, false)
	second.noDirectChange(t, before)
}

func judgeWriteBoth(t *testing.T, f *judgeAvailabilityFixture, first, second *judgeScreenProbe, path, body string, want judgeScreenState) {
	t.Helper()
	before := second.count.Load()
	postJudgeSetting(t, first, path, body, 200, true)
	second.directChange(t, before)
	checkJudgeWriteBoth(t, f, first, second, want)
}

func checkJudgeWriteBoth(t *testing.T, f *judgeAvailabilityFixture, first, second *judgeScreenProbe, want judgeScreenState) {
	t.Helper()
	for _, p := range []*judgeScreenProbe{first, second} {
		batch := screenBatch(t, p.events)
		p.readDone(t)
		row := screenFind(t, batch, "rows").data["judge"].(map[string]any)
		tables := screenFind(t, batch, "tables").data["tables"].([]any)
		if row["name"] != want.name || row["status"] != want.status || !slices.Contains(tables, any("login")) {
			t.Fatal("judge row did not follow the save", row, tables, want)
		}
		checkJudgeCard(t, f, p, want)
	}
}

func checkJudgeCard(t *testing.T, f *judgeAvailabilityFixture, p *judgeScreenProbe, want judgeScreenState) {
	before := p.count.Load()
	text := servedConsoleText(t, p.handler, "/api/settings")
	if strings.Contains(text, "good-key") || strings.Contains(text, "second-key") {
		t.Fatal("judge key leaked in settings response")
	}
	var response struct {
		Judge struct {
			Mode, Provider, Model, URL string
			Ready, Enabled, Key        bool
			Unused                     []string
		} `json:"judge"`
	}
	designOK(t, json.Unmarshal([]byte(text), &response))
	j := response.Judge
	if j.Mode != want.mode || j.Provider != want.provider || j.Model != want.model || j.URL != want.url || j.Ready != want.ready || j.Enabled != want.enabled || j.Key != want.key || len(j.Unused) != want.unused {
		t.Fatal("settings card did not follow the save", j, want)
	}
	reading := f.host.readJudge(contractContext(t))
	settings := &config.Judge{Provider: want.provider, Model: want.model, URL: want.url}
	if reading.Error != "" || reading.Ready == nil || *reading.Ready != want.ready || reading.Identity != judgeIdentity(settings, "") {
		t.Fatal("running judge did not follow the save", reading, want)
	}
	p.idle(t, before)
}

func boolCount(value bool) int {
	if value {
		return 1
	}
	return 0
}

func writeProviderLogin(t *testing.T, path, name, tag string, expires, stamp time.Time) {
	data, err := json.Marshal(codex.Auth{Provider: name, AccessToken: tag + "-access", RefreshToken: tag + "-refresh", AccountID: tag + "-account", UserAgent: "claude-cli/" + tag, ExpiresAt: expires})
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, path, string(data))
	if err := os.Chtimes(path, stamp, stamp); err != nil {
		t.Fatal(err)
	}
}
