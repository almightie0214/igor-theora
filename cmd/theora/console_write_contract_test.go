package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func caseConsoleWriteSourceBoundary(t *testing.T) {
	testHome(t)
	a, _ := executionTestProject(t)
	b, _ := executionTestProject(t)
	home := filepath.Join(a, "home")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b}})
	sa, err := store.Open(filepath.Join(a, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sa.Close() })
	signals := newConsoleSignals(context.Background())
	c := newConsoleControl(context.Background(), a, "", signals)
	h := uiHandlerControl(sa, a, "127.0.0.1:1234", "", signals, c)
	sources := consoleProjectSources(a).Sources
	foreign, current := sources[1].ID, sources[0].ID
	target, err := json.Marshal(filepath.Join(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/settings/limits", "/project/add", "/engine/wake"} {
		body := `{"path":` + string(target) + `}`
		if path == "/settings/limits" {
			body = `{"human_wait":"20m","max_parallel_tasks":3,"compaction_percent":50,"run_idle_timeout":"30m"}`
		}
		if path == "/engine/wake" {
			body = `{}`
		}
		if out := projectRequest(h, "POST", path+"?project="+foreign, "application/json", body); out.Code != 400 || strings.Contains(out.Body.String(), "max_parallel_tasks") || strings.Contains(out.Body.String(), "repository") {
			t.Fatal(path, "foreign source was accepted past the boundary", out.Code, out.Body)
		}
		if out := projectRequest(h, "POST", path+"?project="+foreign+"&project="+foreign, "application/json", body); out.Code != 400 {
			t.Fatal(path, "repeated source", out.Code, out.Body)
		}
	}
	if out := projectRequest(h, "POST", "/settings/limits?project="+strings.Repeat("0", 64), "application/json", `{"human_wait":"20m","max_parallel_tasks":3,"compaction_percent":50,"run_idle_timeout":"30m"}`); out.Code != 400 {
		t.Fatal("unknown source", out.Code, out.Body)
	}
	if out := projectRequest(h, "POST", "/settings/limits?project="+current+"&days=7", "application/json", `{"human_wait":"20m","max_parallel_tasks":3,"compaction_percent":50,"run_idle_timeout":"30m"}`); out.Code != 400 {
		t.Fatal("extra query", out.Code, out.Body)
	}
	if out := projectRequest(h, "POST", "/settings/limits?project="+current, "application/json", `{"human_wait":"20m","max_parallel_tasks":3,"compaction_percent":50,"run_idle_timeout":"30m"}`); out.Code != 200 {
		t.Fatal("current source", out.Code, out.Body)
	}
	// A remove by list name would succeed if the source boundary let the request through, so 400 is the boundary itself.
	checkForeignProjectWrites(t, h, foreign, filepath.Base(b))
}

func checkForeignProjectWrites(t *testing.T, h http.Handler, foreign, name string) {
	for _, path := range []string{"/project/remove", "/project/rename", "/project/prefix", "/project/path"} {
		body := string(mustJSON(t, consoleRow{"name": name}))
		if path == "/project/rename" {
			body = string(mustJSON(t, consoleRow{"name": name, "new_name": "other"}))
		}
		if path == "/project/prefix" {
			body = string(mustJSON(t, consoleRow{"name": name, "prefix": "XY"}))
		}
		if path == "/project/path" {
			body = string(mustJSON(t, consoleRow{"name": name, "path": filepath.Join(t.TempDir(), "moved")}))
		}
		if out := projectRequest(h, "POST", path+"?project="+foreign, "application/json", body); out.Code != 400 {
			t.Fatal(path, "foreign source reached the list", out.Code, out.Body)
		}
	}
}

func checkConsoleGoalAdd(t *testing.T, body string, want []graph.Task) {
	if len(body) <= 64*1024 {
		t.Fatal("goal card fixture must exceed 64 KiB")
	}
	_, s, _, h := writeConsole(t)
	t.Setenv("PATH", t.TempDir())
	r := consolePost(h, "/goal/add", body)
	var response map[string]any
	if err := json.Unmarshal(r.Body.Bytes(), &response); err != nil || r.Code != 200 {
		t.Fatal("console registration must not include CLI width", r.Code, r.Body, err)
	}
	var card struct{ Design string }
	designOK(t, json.Unmarshal([]byte(body), &card))
	goal, err := s.Goal(context.Background(), "g")
	if err != nil || goal.Design != card.Design {
		t.Fatalf("stored design: %v, bytes=%d; want %d", err, len(goal.Design), len(card.Design))
	}
	got, err := s.Tasks(context.Background(), "g")
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, want, err)
	}
	if r := consolePost(h, "/goal/add", body); r.Code != 409 {
		t.Fatal(r.Code, r.Body)
	}
	for _, bad := range []string{strings.Replace(body, `"id":"g"`, `"id":"Bad"`, 1), strings.Replace(body, `["t1"]`, `["missing"]`, 1), strings.Replace(body, `"title":"goal"`, `"title":"goal","unknown":true`, 1)} {
		if r := consolePost(h, "/goal/add", bad); r.Code != 400 {
			t.Fatal(r.Code, r.Body)
		}
	}
}

func caseConsoleRolesSaveAndConflict(t *testing.T) {
	t.Run("FixRounds", caseConsoleFixRounds)
	testHome(t)
	dir, _, _, h := writeConsole(t)
	path := settingsFileIn("theora.json")
	writeTestFile(t, path, `{"roles":{"implementer":{"provider":"codex","model":"gpt-6.1-sol","effort":"high"},"reviewer":{"provider":"codex","model":"gpt-6.1-sol","effort":"high"},"curator":{"provider":"codex","model":"gpt-6.1-sol","effort":"low"},"retro":{"provider":"codex","model":"gpt-6.1-sol","effort":"low"},"checker":{"provider":"codex","model":"gpt-6.1-sol","effort":"low"},"librarian":{"provider":"codex","model":"gpt-6.1-sol","effort":"low"}}}`)
	settings, err := consoleSettings(dir)
	if err != nil || len(settings["roles"].(map[string][]config.Role)) != 6 {
		t.Fatal(settings, err)
	}
	roles := settings["roles"].(map[string][]config.Role)
	before := append([]config.Role{}, roles["reviewer"]...)
	roles["reviewer"][0].ServiceTier = "priority"
	body, _ := json.Marshal(consoleRow{"role": "reviewer", "before": before, "entries": roles["reviewer"]})
	out := consolePost(h, "/settings/roles", string(body))
	if out.Code != 200 {
		t.Fatal(out.Code, out.Body)
	}
	var response consoleRolesSnapshot
	cfg, err := config.ParseWith(path, []byte("{}"), []byte(readFileString(t, path)))
	if json.Unmarshal(out.Body.Bytes(), &response) != nil || err != nil || !reflect.DeepEqual(cfg.Roles.Reviewer.Entries(), roles["reviewer"]) || !reflect.DeepEqual(response.Roles, consoleRoleLists(cfg.Roles)) || response.Revision == "" || len(response.Inherited) != 0 {
		t.Fatalf("saved %+v response %+v: %v", cfg.Roles, response, err)
	}
	for _, name := range []string{"curator", "retro", "checker", "librarian"} {
		if response.Roles[name][0].ServiceTier != "priority" || response.Roles[name][0].Effort != "low" {
			t.Fatal("optional tier must follow reviewer without claiming whole-role inheritance", name, response)
		}
	}
	saved := readFileString(t, path)
	if r := consolePost(h, "/settings/roles", string(body)); r.Code != 409 || readFileString(t, path) != saved {
		t.Fatal(r.Code, r.Body)
	}
	t.Run("CheckerSelectAndDisable", caseConsoleCheckerSelectAndDisable)
}

func caseConsoleFixRounds(t *testing.T) {
	t.Run("language", caseLimitLanguages)
	t.Run("PartialRevision", caseConsolePartialRevision)
	testHome(t)
	_, _, c, h := writeConsole(t)
	c.wakeEngine = func(string, string) {}
	writeTestFile(t, settingsPath(), `{"limits":{"max_fix_rounds":9}}`)
	for _, value := range []string{"null", "0", "-1", "1.5", `"3"`} {
		before := readFileString(t, settingsPath())
		body := `{"max_parallel_tasks":3,"compaction_percent":50,"run_idle_timeout":"30m","human_wait":"20m","max_fix_rounds":` + value + `}`
		if r := consolePost(h, "/settings/limits", body); r.Code != 400 || readFileString(t, settingsPath()) != before {
			t.Fatal("invalid rounds changed file", value, r.Code, r.Body)
		}
	}
	for _, value := range []string{"", `,"max_fix_rounds":21`} {
		body := `{"max_parallel_tasks":3,"compaction_percent":50,"run_idle_timeout":"30m","human_wait":"20m"` + value + `}`
		r := consolePost(h, "/settings/limits", body)
		if r.Code != 200 {
			t.Fatal(r.Code, r.Body)
		}
		want := float64(9)
		if value != "" {
			want = 21
		}
		var saved consoleRow
		designOK(t, json.Unmarshal(r.Body.Bytes(), &saved))
		var settings struct{ Limits map[string]any }
		designOK(t, json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &settings))
		cfg, err := config.ParseWith(settingsPath(), []byte("{}"), []byte(readFileString(t, settingsPath())))
		if err != nil || saved["max_fix_rounds"] != want || settings.Limits["max_fix_rounds"] != want || cfg.Limits.MaxFixRounds != int(want) {
			t.Fatal("rounds did not persist/reload", saved, settings, cfg, err)
		}
	}
}

func caseLimitLanguages(t *testing.T) {
	testHome(t)
	_, _, _, h := writeConsole(t)
	home, err := os.UserHomeDir()
	designOK(t, err)
	for _, language := range lang.Languages() {
		designOK(t, lang.Save(home, language.Code))
		for _, row := range []struct{ path, body, message string }{
			{"/judge/cap", `{"monthly_usd_cap":null}`, "월 상한은 0 이상의 유한한 금액이어야 합니다."},
			{"/settings/limits", `{"max_parallel_tasks":3,"compaction_percent":50,"run_idle_timeout":"30m","human_wait":"20m","max_fix_rounds":null}`, "수정 round 수는 양의 정수여야 합니다."},
		} {
			r := consolePost(h, row.path, row.body)
			var data struct{ Error string }
			designOK(t, json.Unmarshal(r.Body.Bytes(), &data))
			want := lang.Text(language.Code, row.message)
			if r.Code != 400 || data.Error != want || language.Code != "ko" && want == row.message {
				t.Fatal("limit error language", language.Code, row.path, r.Code, data.Error)
			}
		}
	}
}

func caseConsoleCheckerSelectAndDisable(t *testing.T) {
	testHome(t)
	dir, _, _, h := writeConsole(t)
	path := settingsFileIn("theora.json")
	writeTestFile(t, path, `{"roles":{"implementer":{"provider":"codex","model":"gpt-6.1-sol","effort":"high"},"reviewer":{"provider":"codex","model":"gpt-6.1-sol","effort":"high","service_tier":"priority"}}}`)
	original := readFileString(t, path)
	if out := consolePost(h, "/settings/roles", `{"role":"maestro","before":[],"entries":[]}`); out.Code != 400 || !strings.Contains(out.Body.String(), "unknown role") || readFileString(t, path) != original {
		t.Fatal("deleted role write must leave the file intact", out.Code, out.Body)
	}
	var snapshot consoleRolesSnapshot
	designOK(t, json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &snapshot))
	if len(snapshot.Roles) != 6 || len(snapshot.Roles["implementer"]) != 1 || len(snapshot.Roles["reviewer"]) != 1 || len(snapshot.Inherited) != 0 {
		t.Fatal("two required roles must load without filling optional roles", snapshot)
	}
	for _, name := range []string{"curator", "retro", "checker", "librarian"} {
		for _, selected := range []bool{true, false} {
			settings, err := consoleSettings(dir)
			if err != nil {
				t.Fatal(err)
			}
			before := settings["roles"].(map[string][]config.Role)[name]
			entries := []config.Role{}
			if selected {
				if len(before) != 0 || settings["roles_inherited"].(map[string]string)[name] != "" {
					t.Fatal("omitted optional role must stay off", name, settings)
				}
				entries = append(entries, settings["roles"].(map[string][]config.Role)["implementer"]...)
				entries[0].ServiceTier = "default"
			}
			body := mustJSON(t, consoleRow{"role": name, "before": before, "entries": entries})
			out := consolePost(h, "/settings/roles", string(body))
			if out.Code != 200 {
				t.Fatal(name, selected, out.Code, out.Body)
			}
			checkConsoleRoleWritten(t, path, name, entries, out)
		}
	}
}

func checkConsoleRoleWritten(t *testing.T, path, name string, entries []config.Role, out *httptest.ResponseRecorder) {
	cfg, err := config.ParseWith(path, []byte("{}"), []byte(readFileString(t, path)))
	var response consoleRolesSnapshot
	if err != nil || json.Unmarshal(out.Body.Bytes(), &response) != nil || !reflect.DeepEqual(consoleRoleLists(cfg.Roles)[name], entries) || !reflect.DeepEqual(response.Roles[name], entries) || response.Inherited[name] != "" {
		t.Fatal(name, cfg.Roles, response, err)
	}
	var written struct{ Roles map[string]map[string]any }
	if err := json.Unmarshal([]byte(readFileString(t, path)), &written); err != nil {
		t.Fatal(err)
	}
	selected := len(entries) != 0
	if selected && written.Roles[name]["service_tier"] != "default" || !selected && written.Roles[name] != nil {
		t.Fatal("Fast off must survive reload against reviewer priority", name, written)
	}
}

func caseConsoleWritesRejectForeignOrigin(t *testing.T) {
	t.Run("wake registered projects", checkConsoleEngineWake)
	testHome(t)
	_, _, _, h := writeConsole(t)
	paths := []string{"/settings/roles", "/provider/connect", "/provider/disconnect", "/provider/order", "/project/add", "/project/remove", "/project/rename", "/project/prefix", "/project/path", "/goal/add", "/quota/refresh", "/engine/start", "/engine/wake", "/engine/stop", "/ui/restart", "/ui/stop"}
	for _, path := range paths {
		req := httptest.NewRequest("POST", "http://localhost:1234"+path, strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://foreign.invalid")
		out := httptest.NewRecorder()
		h.ServeHTTP(out, req)
		if out.Code != 403 || !strings.Contains(out.Header().Get("Content-Type"), "application/json") || !strings.Contains(out.Body.String(), `"error"`) {
			t.Fatalf("%s: %d %s", path, out.Code, out.Body)
		}
		req = httptest.NewRequest("GET", "http://localhost:1234"+path, nil)
		out = httptest.NewRecorder()
		h.ServeHTTP(out, req)
		if path == "/settings/roles" {
			if out.Code != 200 || !strings.Contains(out.Header().Get("Content-Type"), "text/html") || !strings.Contains(out.Body.String(), "/static/console.js") {
				t.Fatalf("roles page: %d %s", out.Code, out.Body)
			}
		} else if out.Code != 405 || out.Header().Get("Allow") != "POST" {
			t.Fatalf("%s: %d", path, out.Code)
		}
	}
	for _, body := range []string{`{"unknown":1}`, `null`, `{} {}`, `{"x":"` + strings.Repeat("a", 65536) + `"}`} {
		if r := consolePost(h, "/ui/stop", body); r.Code != 400 {
			t.Fatal(r.Code, r.Body)
		}
	}
}

func checkConsoleEngineWake(t *testing.T) {
	testHome(t)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	_, _, _, h := writeConsole(t)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: t.TempDir()}, {Path: t.TempDir()}})
	address, accepted := quotaListener(t)
	root, err := engineRoot()
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(root, ".theora", "data", "run.state"), fmt.Sprintf(`{"writer_pid":%d}`, os.Getpid()))
	writeTestFile(t, runtimePath(root, "execution.json"), string(mustJSON(t, executionEndpoint{PID: os.Getpid(), Address: address})))
	for _, body := range []string{`{"unknown":1}`, `null`, `{} {}`} {
		if r := consolePost(h, "/engine/wake", body); r.Code != 400 {
			t.Fatal(body, r.Code, r.Body)
		}
	}
	if r := consolePost(h, "/engine/wake", `{}`); r.Code != 200 {
		t.Fatal(r.Code, r.Body)
	}
	for i := 0; i < 2; i++ {
		awaitSignal(t, accepted)
	}
}

func caseConsoleCacheSettings(t *testing.T) {
	testHome(t)
	dir, s, c, h := cacheConsole(t)
	path := settingsFileIn("theora.json")
	original := `{"roles": {"implementer": {"provider":"codex","model":"custom","effort":"high"}}, "limits": {"no_progress_window": 7}, "tools": {"run_idle_timeout": "45m"}}`
	writeTestFile(t, path, original)
	wakes := 0
	c.wakeEngine = func(project, address string) {
		wakes++
		cfg, err := config.ParseWith(path, []byte("{}"), []byte(readFileString(t, path)))
		if project != c.home || address != "127.0.0.1:1234" || err != nil || cfg.Cache.ChatMinutes != 12 {
			t.Error("wake before save", cfg, err)
		}
	}
	if settings, err := consoleSettings(dir); err != nil || settings["cache"].(config.Cache).ChatMinutes != 10 {
		t.Fatal(settings, err)
	}
	cacheSaveRejections(t, h, path, original, &wakes)
	if r := consolePost(h, "/settings/cache", `{"chat_minutes":12}`); r.Code != 200 || r.Body.String() != "{\"chat_minutes\":12}\n" {
		t.Fatal(r.Code, r.Body)
	}
	cacheSaveKeepsKeys(t, path, original, wakes)
	if settings, err := consoleSettings(dir); err != nil || settings["cache"].(config.Cache).ChatMinutes != 12 {
		t.Fatal(settings, err)
	}
	writeTestFile(t, path, `{"tools":{"run_idle_timeout":"-1s"}}`)
	if r := consolePost(h, "/settings/cache", `{"chat_minutes":12}`); r.Code != 500 {
		t.Fatal(r.Code, r.Body)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != `{"tools":{"run_idle_timeout":"-1s"}}` {
		t.Fatal("failed validation published file", string(data), err)
	}
	if wakes != 1 {
		t.Fatal("failed save woke engine", wakes)
	}
	cacheSeedRecords(t, s)
	cacheReportPeriods(t, h)
	cacheReportEmptyPeriod(t)
	cacheReportRejections(t, h)
	cacheReportFailure(t, s, h)
}

func cacheSaveRejections(t *testing.T, h http.Handler, path, original string, wakes *int) {
	for _, body := range []string{``, `{}`, `{"keep_alive":{"claude":true}}`, `{"chat_minutes":0}`, `{"chat_minutes":61}`, `{"chat_minutes":1.5}`, `{"chat_minutes":null}`, `{"chat_minutes":"12"}`, `{"chat_minutes":12,"unknown":1}`} {
		if r := consolePost(h, "/settings/cache", body); r.Code != 400 {
			t.Fatal(body, r.Code, r.Body)
		}
		if after := readFileString(t, path); after != original || *wakes != 0 {
			t.Fatal("rejected save changed file or woke engine", body, after, *wakes)
		}
	}
}

func cacheSaveKeepsKeys(t *testing.T, path, original string, wakes int) {
	var before, after map[string]json.RawMessage
	_ = json.Unmarshal([]byte(original), &before)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &after); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"roles", "limits", "tools"} {
		if string(before[key]) != string(after[key]) {
			t.Fatal("raw key changed", key)
		}
	}
	cfg, err := config.ParseWith(path, []byte("{}"), []byte(readFileString(t, path)))
	if err != nil || cfg.Cache.ChatMinutes != 12 || wakes != 1 {
		t.Fatal(cfg, wakes, err)
	}
}

// The week includes the 3-day run but not the 24-day run; both still contribute to the collection start.
func cacheSeedRecords(t *testing.T, s *store.Store) {
	ctx := context.Background()
	ref := seedTask(t, s)
	for _, sample := range []struct {
		ago    time.Duration
		result string
		model  string
	}{
		{time.Hour, "prefix", "m"}, {time.Hour, "hit_5_60", "m"}, {time.Hour, "", "m"},
		{time.Hour, "unknown", "n"}, {time.Hour * 24 * 3, "gap_60", "m"}, {time.Hour * 24 * 24, "target", "m"},
	} {
		at := time.Now().Add(-sample.ago)
		run, err := s.StartRun(ctx, store.Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "implement", StartedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		payload := fmt.Sprintf(`{"Provider":"claude","Model":%q,"Usage":{"Input":10,"CachedInput":4,"CacheWrite5m":1,"Known":{"Input":true,"CachedInput":true,"CacheWrite5m":true}},"Cache":{"Result":%q,"GapSeconds":30}}`, sample.model, sample.result)
		if err := s.AppendEvent(ctx, run, "model_response", payload, at); err != nil {
			t.Fatal(err)
		}
	}
}

func cacheReportPeriods(t *testing.T, h http.Handler) {
	for _, tc := range []struct {
		days          string
		prefix, gap60 float64
		target        float64
	}{
		{"", 1, 1, 0},
	} {
		report := cacheReadReport(t, h, tc.days)
		if report["since"] == nil {
			t.Fatalf("%s lost the collection start %v", tc.days, report)
		}
		rows := report["rows"].([]any)
		if len(rows) != 2 {
			t.Fatalf("%s rows %v", tc.days, rows)
		}
		oneHour := rows[0].(map[string]any)
		if oneHour["provider"] != "claude" || oneHour["model"] != "m" {
			t.Fatalf("%s row %v", tc.days, oneHour)
		}
		counts := oneHour["counts"].(map[string]any)
		if counts["prefix"] != tc.prefix {
			t.Fatalf("%s counts %v", tc.days, counts)
		}
		if got, _ := counts["gap_60"].(float64); got != tc.gap60 {
			t.Fatalf("%s gap_60 %v", tc.days, counts)
		}
		// An absent reason is a zero the table renders, not a stored value.
		if _, stored := counts["target"]; stored != (tc.target == 1) {
			t.Fatalf("%s old break presence %v", tc.days, counts)
		}
		fiveMinutes := rows[1].(map[string]any)
		if fiveMinutes["model"] != "n" || fiveMinutes["counts"].(map[string]any)["unknown"] != float64(1) {
			t.Fatalf("%s row %v", tc.days, fiveMinutes)
		}
	}
}

func cacheReportEmptyPeriod(t *testing.T) {
	_, s, _, h := cacheConsole(t)
	ref := seedTask(t, s)
	at := time.Now().Add(-time.Hour * 24 * 40)
	run, err := s.StartRun(context.Background(), store.Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "implement", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(context.Background(), run, "model_response", `{"Provider":"claude","Model":"m","Usage":{"Input":10,"Known":{"Input":true}},"Cache":{"Result":"gap_60"}}`, at); err != nil {
		t.Fatal(err)
	}
	report := cacheReadReport(t, h, "")
	if len(report["rows"].([]any)) != 0 {
		t.Fatalf("a 40-day-old record entered the week %v", report)
	}
	if report["since"] == nil {
		t.Fatalf("an empty period lost the collection start %v", report)
	}
}

func caseCacheEffects(t *testing.T) {
	testHome(t)
	for _, tc := range []struct {
		name, provider, model string
		reads, kept           int
		input                 int
		want                  any
	}{
		{"fable", "claude", "claude-fable-5-1", 1, 500, 1000, -64.0},
		{"fable 5.2", "claude", "claude-fable-5-2", 1, 500, 1000, -64.0},
		{"opus", "claude", "claude-opus-5-5", 1, 500, 1000, -61.0},
		{"haiku", "claude", "claude-haiku-5-5", 1, 500, 1000, -55.1},
		{"xai", "xai", "grok-4.7", 1, 500, 1000, nil},
		{"hive", "hive", "deepseek-ai/deepseek-v4.1-flash-1017", 1, 500, 1000, nil},
		{"codex", "codex", "gpt-6.1-sol", 1, 500, 1000, nil},
		{"coral", "coral", "deepseek-v4.1-flash-fast", 1, 500, 1000, nil},
		{"extra spending", "claude", "claude-opus-5-5", 1, 0, 1000, 27.4},
		{"no keep alive", "claude", "claude-opus-5-5", 0, 500, 1000, nil},
		{"unknown price", "claude", "unknown", 1, 500, 1000, nil},
		{"zero denominator", "claude", "claude-opus-5-5", 1, 0, 0, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, s, _, h := cacheConsole(t)
			ref := seedTask(t, s)
			ctx, at := contractContext(t), time.Now().UTC().Truncate(time.Second)
			id, err := s.StartRun(ctx, store.Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "implement", StartedAt: at})
			designOK(t, err)
			for _, call := range cacheEffectCalls(tc.provider, tc.model, tc.input, tc.reads, tc.kept) {
				payload, err := json.Marshal(call)
				designOK(t, err)
				designOK(t, s.AppendEvent(ctx, id, "model_response", string(payload), at))
			}
			report := cacheReadReport(t, h, "")
			rows := report["rows"].([]any)
			if report["days"] != float64(7) || len(rows) != 1 {
				t.Fatal("fixed-week model report", report)
			}
			row := rows[0].(map[string]any)
			if row["effect"] != tc.want {
				t.Fatalf("effect = %v, want %v; row %v", row["effect"], tc.want, row)
			}
			if _, exists := row["effect"]; !exists {
				t.Fatal("undefined effect must be explicit null", row)
			}
		})
	}
}

// One response reports the cache costs, another the kept tokens it reused, and a refresh
// request the keep-alive reads that share the same provider and model row.
func cacheEffectCalls(provider, model string, input, reads, kept int) []map[string]any {
	known := map[string]bool{"Input": true, "CachedInput": true, "CacheWrite5m": true, "CacheWrite1h": true}
	base := map[string]any{"Provider": provider, "Model": model}
	cached, write := 800, 100
	if input == 0 {
		cached, write = 0, 0
	}
	calls := []map[string]any{}
	main := map[string]any{"Usage": map[string]any{"Input": input, "CachedInput": cached, "CacheWrite5m": write, "CacheWrite1h": 0, "Known": known}}
	if kept > 0 {
		// The response that kept its previous prompt alive reports what it read from the cache.
		main["Usage"] = map[string]any{"Input": input - kept, "CachedInput": cached - kept, "CacheWrite5m": write - 50, "CacheWrite1h": 0, "Known": known}
		keptCall := map[string]any{"Usage": map[string]any{"Input": kept, "CachedInput": kept, "CacheWrite5m": 50, "CacheWrite1h": 0, "Known": known},
			"Cache": map[string]any{"Kept": true}}
		calls = append(calls, withBase(base, keptCall))
	}
	calls = append(calls, withBase(base, main))
	if reads > 0 {
		refresh := map[string]any{"Refresh": true, "Usage": map[string]any{"Input": 400, "CachedInput": 350, "CacheWrite5m": 20, "CacheWrite1h": 0, "Known": known}}
		calls = append(calls, withBase(base, refresh))
	}
	return calls
}

func withBase(base, call map[string]any) map[string]any {
	merged := map[string]any{}
	for key, value := range base {
		merged[key] = value
	}
	for key, value := range call {
		merged[key] = value
	}
	return merged
}

func cacheReadReport(t *testing.T, h http.Handler, query string) consoleRow {
	out := consoleCacheGet(t, h, "/api/settings/cache"+query)
	if out.Code != 200 {
		t.Fatal(query, out.Code, out.Body)
	}
	var report consoleRow
	if err := json.Unmarshal(out.Body.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	return report
}

func cacheReportRejections(t *testing.T, h http.Handler) {
	for _, bad := range []string{"?days=1", "?days=7", "?days=30", "?days=2", "?days=0", "?days=abc", "?days=", "?days=7&days=1", "?days=7&unknown=1", "?unknown=1", "?days=%ZZ", "?days=7;x=1"} {
		if out := consoleCacheGet(t, h, "/api/settings/cache"+bad); out.Code != 400 {
			t.Fatal(bad, out.Code, out.Body)
		}
	}
	req := httptest.NewRequest("GET", "http://localhost:1234/api/settings/cache", nil)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	out := httptest.NewRecorder()
	h.ServeHTTP(out, req)
	if out.Code != 403 {
		t.Fatal("cross-site read", out.Code, out.Body)
	}
}

func cacheReportFailure(t *testing.T, s *store.Store, h http.Handler) {
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	out := consoleCacheGet(t, h, "/api/settings/cache")
	if out.Code != 500 || !strings.Contains(out.Body.String(), "error") {
		t.Fatal(out.Code, out.Body)
	}
}

func consoleCacheGet(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", "http://localhost:1234"+path, nil)
	out := httptest.NewRecorder()
	h.ServeHTTP(out, req)
	return out
}

func cacheConsole(t *testing.T) (string, *store.Store, *consoleControl, http.Handler) {
	dir := t.TempDir()
	configProject(t, dir)
	path := settingsFileIn("theora.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(filepath.Join(dir, "test.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	signals := newConsoleSignals(context.Background())
	c := newConsoleControl(context.Background(), dir, "127.0.0.1:1234", signals)
	return dir, s, c, uiHandlerControl(s, dir, "127.0.0.1:1234", "127.0.0.1:1234", signals, c)
}

func consolePost(h http.Handler, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", "http://localhost:1234"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	out := httptest.NewRecorder()
	h.ServeHTTP(out, req)
	return out
}

func quotaListener(t *testing.T) (string, <-chan struct{}) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(contractContext(t))
	done := make(chan struct{})
	t.Cleanup(func() { cancel(); listener.Close(); awaitSignal(t, done) })
	accepted := make(chan struct{}, 16)
	go func() {
		defer close(done)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			conn.Close()
			select {
			case accepted <- struct{}{}:
			case <-ctx.Done():
				return
			}
		}
	}()
	return listener.Addr().String(), accepted
}

func writeConsole(t *testing.T) (string, *store.Store, *consoleControl, http.Handler) {
	return writeConsoleWake(t, "127.0.0.1:1")
}

func mustJSON(t *testing.T, value any) []byte {
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func caseConsoleProjectManage(t *testing.T) {
	testHome(t)
	t.Run("calls", caseConsoleProjectManageCalls)
	t.Run("refusals", caseConsoleProjectRejects)
	t.Run("inspect", caseConsoleProjectInspect)
}

func caseConsoleProjectManageCalls(t *testing.T) {
	testHome(t)
	projectHome(t)
	_, _, c, h := writeConsole(t)
	dir := t.TempDir()
	var added arguments
	var removed, renamedFrom, renamedTo, movedName, movedPath, movedClone string
	c.projectAdd = func(_ context.Context, a arguments, _ string, out io.Writer) (int, error) {
		added = a
		fmt.Fprint(out, "added")
		return 0, nil
	}
	c.projectRemove = func(_ context.Context, name string, out io.Writer) (int, error) {
		removed = name
		fmt.Fprint(out, "removed")
		return 0, nil
	}
	c.projectRename = func(name, next string, out io.Writer) (int, error) {
		renamedFrom, renamedTo = name, next
		fmt.Fprint(out, "renamed")
		return 0, nil
	}
	c.projectPath = func(_ context.Context, name, path, clone, _ string, out io.Writer, _ projectInspect, _ projectCloneBoundary) (int, error) {
		movedName, movedPath, movedClone = name, path, clone
		fmt.Fprint(out, "moved")
		return 0, nil
	}
	body := string(mustJSON(t, consoleRow{"path": dir, "name": "N", "clone": "https://example.invalid/r.git"}))
	r := consolePost(h, "/project/add", body)
	if r.Code != 200 || added.project != filepath.Clean(dir) || added.name != "N" || added.clone != "https://example.invalid/r.git" || !strings.Contains(r.Body.String(), "added") {
		t.Fatal(r.Code, r.Body, added)
	}
	if r = consolePost(h, "/project/remove", string(mustJSON(t, consoleRow{"name": "N"}))); r.Code != 200 || removed != "N" {
		t.Fatal(r.Code, r.Body, removed)
	}
	if r = consolePost(h, "/project/rename", string(mustJSON(t, consoleRow{"name": "N", "new_name": "M"}))); r.Code != 200 || renamedFrom != "N" || renamedTo != "M" {
		t.Fatal(r.Code, r.Body, renamedFrom, renamedTo)
	}
	next := filepath.Join(t.TempDir(), "next")
	if r = consolePost(h, "/project/path", string(mustJSON(t, consoleRow{"name": "N", "path": next, "clone": "git@host:repo.git"}))); r.Code != 200 || movedName != "N" || movedPath != next || movedClone != "git@host:repo.git" {
		t.Fatal(r.Code, r.Body, movedName, movedPath, movedClone)
	}
}

func caseConsoleProjectRejects(t *testing.T) {
	testHome(t)
	projectHome(t)
	_, _, c, h := writeConsole(t)
	c.projectAdd = func(context.Context, arguments, string, io.Writer) (int, error) {
		t.Fatal("refused add ran")
		return 0, nil
	}
	c.projectPath = func(context.Context, string, string, string, string, io.Writer, projectInspect, projectCloneBoundary) (int, error) {
		t.Fatal("refused path move ran")
		return 0, nil
	}
	dir := t.TempDir()
	for _, body := range []string{
		`{"path":"relative"}`,
		`{"path":""}`,
		string(mustJSON(t, consoleRow{"path": dir, "unknown": 1})),
	} {
		if r := consolePost(h, "/project/add", body); r.Code != 400 {
			t.Fatal(body, r.Code, r.Body)
		}
	}
	if r := consolePost(h, "/project/remove", `{"name":"N","unknown":1}`); r.Code != 400 {
		t.Fatal(r.Code, r.Body)
	}
	if r := consolePost(h, "/project/path", `{"name":"N","path":"relative"}`); r.Code != 400 || !strings.Contains(r.Body.String(), "path must be an absolute project path") {
		t.Fatal(r.Code, r.Body)
	}
	c.projectRemove = func(context.Context, string, io.Writer) (int, error) {
		return 2, fmt.Errorf("%w: 실행 중", errProjectBusy)
	}
	if r := consolePost(h, "/project/remove", `{"name":"N"}`); r.Code != 400 || !strings.Contains(r.Body.String(), "프로젝트가 사용 중이다") {
		t.Fatal(r.Code, r.Body)
	}
	c.projectRemove = projectRemove
	if r := consolePost(h, "/project/remove", `{"name":"missing"}`); r.Code != 400 || !strings.Contains(r.Body.String(), "목록에 없는 프로젝트") {
		t.Fatal(r.Code, r.Body)
	}
}

type projectInspectBody struct {
	State    string      `json:"state"`
	Theora   bool        `json:"theora"`
	Actions  projectPlan `json:"actions"`
	Failures []string    `json:"failures"`
}

func caseConsoleProjectInspect(t *testing.T) {
	testHome(t)
	projectHome(t)
	_, _, c, h := writeConsole(t)
	previous := consoleProjectInspect
	t.Cleanup(func() { consoleProjectInspect = previous })
	dir := t.TempDir()
	writeTestFile(t, projectConfigPath(dir), `{"project":{"branch":"main"}}`)
	checkInspectMissing(t, h)
	checkInspectNoGit(t, h, dir)
	checkInspectFailures(t, c, h, dir)
	checkInspectQuery(t, h, dir)
}

func checkInspectMissing(t *testing.T, h http.Handler) {
	missing := filepath.Join(t.TempDir(), "absent")
	r := consoleGetRequest(h, "/api/project/inspect?path="+urlQuery(missing))
	if r.Code != 200 {
		t.Fatal(r.Code, r.Body)
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatal("inspect created a missing path", err)
	}
}

func checkInspectNoGit(t *testing.T, h http.Handler, dir string) {
	stub := &projectStub{}
	consoleProjectInspect = func(context.Context, string) (projectRepository, string, []error) {
		return stub, "main", nil
	}
	before := projectTree(t, dir)
	view := readProjectInspect(t, h, dir)
	_, _, plan, failures := projectSetup(context.Background(), dir, consoleProjectInspect)
	plan = projectPlanFiles(plan)
	view.Actions = projectPlanFiles(view.Actions)
	if view.State != "no_git" || !view.Theora || len(failures) != 0 || !reflect.DeepEqual(view.Actions, plan) {
		t.Fatal(view, plan, failures)
	}
	for _, call := range stub.calls {
		if len(call.args) > 0 && call.args[0] == "fetch" {
			t.Fatal("inspect fetched", stub.calls)
		}
	}
	if !reflect.DeepEqual(projectTree(t, dir), before) {
		t.Fatal("inspect wrote", before, projectTree(t, dir))
	}
}

func checkInspectFailures(t *testing.T, c *consoleControl, h http.Handler, dir string) {
	consoleProjectInspect = func(context.Context, string) (projectRepository, string, []error) {
		return nil, "", []error{errors.New("invalid repository"), errors.New("path too long")}
	}
	c.projectAdd = func(ctx context.Context, a arguments, cwd string, out io.Writer) (int, error) {
		return projectAddWithGit(ctx, a, cwd, out, consoleProjectInspect, stalledClone())
	}
	added := consolePost(h, "/project/add", string(mustJSON(t, consoleRow{"path": dir})))
	view := readProjectInspect(t, h, dir)
	if added.Code != 400 || view.State != "invalid" {
		t.Fatal(added.Code, added.Body, view)
	}
	want := []string{"invalid repository", "path too long"}
	if !reflect.DeepEqual(view.Failures, want) {
		t.Fatal(view.Failures)
	}
	for _, line := range want {
		if !strings.Contains(added.Body.String(), line) {
			t.Fatal("add hid a failure line", line, added.Body)
		}
	}
	_, _, _, failures := projectSetup(context.Background(), dir, consoleProjectInspect)
	if len(failures) != len(want) || !reflect.DeepEqual(view.Actions, projectPlan{Files: []string{}}) {
		t.Fatal(view.Actions, failures)
	}
}

func checkInspectQuery(t *testing.T, h http.Handler, dir string) {
	if r := consoleGetRequest(h, "/api/project/inspect?path=relative"); r.Code != 200 || !strings.Contains(r.Body.String(), "path must be an absolute project path") {
		t.Fatal(r.Code, r.Body)
	}
	if r := consolePost(h, "/project/add", `{"path":"relative"}`); r.Code != 400 || !strings.Contains(r.Body.String(), "path must be an absolute project path") {
		t.Fatal(r.Code, r.Body)
	}
	if r := consoleGetRequest(h, "/api/project/inspect?path="+urlQuery(dir)+"&extra=1"); r.Code != 400 {
		t.Fatal(r.Code, r.Body)
	}
	if r := consoleGetRequest(h, "/api/project/inspect"); r.Code != 400 {
		t.Fatal(r.Code, r.Body)
	}
}

func readProjectInspect(t *testing.T, h http.Handler, dir string) projectInspectBody {
	r := consoleGetRequest(h, "/api/project/inspect?path="+urlQuery(dir))
	var view projectInspectBody
	if err := json.Unmarshal(r.Body.Bytes(), &view); err != nil || r.Code != 200 {
		t.Fatal(r.Code, r.Body, err)
	}
	return view
}

func projectPlanFiles(plan projectPlan) projectPlan {
	if plan.Files == nil {
		plan.Files = []string{}
	}
	return plan
}

func caseConsoleInspectSite(t *testing.T) {
	testHome(t)
	_, _, _, h := writeConsole(t)
	req := httptest.NewRequest("GET", "http://localhost:1234/api/project/inspect?path="+urlQuery(t.TempDir()), nil)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	out := httptest.NewRecorder()
	h.ServeHTTP(out, req)
	if out.Code != http.StatusForbidden {
		t.Fatal(out.Code, out.Body)
	}
}

func consoleGetRequest(h http.Handler, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", "http://localhost:1234"+path, nil)
	out := httptest.NewRecorder()
	h.ServeHTTP(out, req)
	return out
}

func urlQuery(path string) string {
	return url.QueryEscape(path)
}

func projectTree(t *testing.T, root string) []string {
	var names []string
	err := filepath.WalkDir(root, func(path string, _ os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		names = append(names, rel)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return names
}

func writeConsoleWake(t *testing.T, wake string) (string, *store.Store, *consoleControl, http.Handler) {
	dir, s := projectStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	signals := newConsoleSignals(ctx)
	c := newConsoleControl(ctx, dir, wake, signals)
	return dir, s, c, uiHandlerControl(s, dir, "127.0.0.1:1234", wake, signals, c)
}
