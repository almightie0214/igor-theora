package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func caseSaveLimitsKeepsOtherKeys(t *testing.T) {
	testHome(t)
	dir, _, c, h := limitsConsole(t)
	path := settingsFileIn("theora.json")
	original := `{"roles": {"implementer": {"provider":"codex","model":"custom","effort":"high"}}, "limits": {"max_attempts": 7}, "tools": {"run_idle_timeout": "45m"}}`
	if settings, err := consoleSettings(dir); err != nil || settings["tools"].(config.Tools).RunIdleTimeout != config.Duration(30*time.Minute) || settings["limits"].(consoleRow)["human_wait"] != config.Duration(20*time.Minute) {
		t.Fatal("default durations", settings, err)
	}
	writeTestFile(t, path, original)
	wakes := 0
	c.wakeEngine = func(project, address string) {
		wakes++
		cfg, err := config.Load(path)
		if project != c.home || address != "127.0.0.1:1234" || err != nil || cfg.Limits.MaxParallelTasks != 4 || cfg.Limits.CompactionPercent != 80 || cfg.Tools.RunIdleTimeout != config.Duration(2*time.Hour) || cfg.Limits.HumanWait != config.Duration(75*time.Minute) {
			t.Error("wake before save", cfg, err)
		}
	}
	out := consolePost(h, "/settings/limits", `{"human_wait":"1h15m","max_parallel_tasks":4,"compaction_percent":80,"run_idle_timeout":"2h"}`)
	var response map[string]any
	if err := json.Unmarshal(out.Body.Bytes(), &response); err != nil || out.Code != 200 || response["human_wait"] != "1h15m" || response["run_idle_timeout"] != "2h" {
		t.Fatal(out.Code, out.Body, err)
	}
	checkLimitsSaved(t, dir, path, original, wakes)
	data := readFileString(t, path)
	t.Run("invalid input leaves file", func(t *testing.T) { limitsSaveRejections(t, h, path, data, &wakes) })
	t.Run("duration error language", func(t *testing.T) { limitsErrorLanguage(t, h) })
	t.Run("write failure leaves file", func(t *testing.T) { limitsSaveFailure(t, h, path, &wakes) })
}

func checkLimitsSaved(t *testing.T, dir, path, original string, wakes int) {
	var before, after map[string]json.RawMessage
	_ = json.Unmarshal([]byte(original), &before)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &after); err != nil {
		t.Fatal(err)
	}
	if string(before["roles"]) != string(after["roles"]) {
		t.Fatal("raw roles changed")
	}
	cfg, err := config.Load(path)
	if err != nil || cfg.Limits.MaxAttempts != 7 || cfg.Limits.CompactionPercent != 80 || cfg.Tools.RunIdleTimeout != config.Duration(2*time.Hour) || cfg.Limits.HumanWait != config.Duration(75*time.Minute) || wakes != 1 {
		t.Fatal(cfg, wakes, err)
	}
	settings, err := consoleSettings(dir)
	if err != nil || settings["limits"].(consoleRow)["compaction_percent"] != 80 || settings["tools"].(config.Tools).RunIdleTimeout != config.Duration(2*time.Hour) || settings["limits"].(consoleRow)["human_wait"] != config.Duration(75*time.Minute) {
		t.Fatal(settings, err)
	}
}

func limitsErrorLanguage(t *testing.T, h http.Handler) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ code, text, humanText string }{
		{"ko", "명령 무출력 한도는 0보다 큰 시간이어야 합니다. 예: 30m", "답변 대기 제한 시간은 0보다 큰 시간이어야 합니다. 예: 20m"},
		{"en", "Command idle timeout must be a positive duration. Example: 30m", "Answer wait timeout must be a positive duration. Example: 20m"},
		{"ja", "コマンド無出力の制限時間には0より大きい時間を指定してください。例: 30m", "回答待ち制限時間は0より長い時間にしてください。例：20m"},
		{"zh-Hans", "命令无输出时限必须是大于 0 的时长。例如：30m", "回答等待时限必须大于0。例如：20m"},
		{"zh-Hant", "命令無輸出時限必須是大於 0 的時間長度。例如：30m", "回答等待時限必須大於0。例如：20m"},
	} {
		if err := lang.Save(home, tc.code); err != nil {
			t.Fatal(err)
		}
		for _, field := range []string{"", `,"run_idle_timeout":null`, `,"run_idle_timeout":"bad"`, `,"run_idle_timeout":"0s"`} {
			out := consolePost(h, "/settings/limits", `{"human_wait":"20m","max_parallel_tasks":4,"compaction_percent":80`+field+`}`)
			var body map[string]any
			if err := json.Unmarshal(out.Body.Bytes(), &body); err != nil || out.Code != 400 || body["error"] != tc.text {
				t.Fatal(tc.code, field, out.Code, out.Body, err)
			}
		}
		for _, field := range []string{"", `,"human_wait":null`, `,"human_wait":"bad"`, `,"human_wait":"0s"`} {
			out := consolePost(h, "/settings/limits", `{"max_parallel_tasks":4,"compaction_percent":80,"run_idle_timeout":"30m"`+field+`}`)
			var body map[string]any
			if err := json.Unmarshal(out.Body.Bytes(), &body); err != nil || out.Code != 400 || body["error"] != tc.humanText {
				t.Fatal(tc.code, field, out.Code, out.Body, err)
			}
		}
	}
}

func limitsSaveRejections(t *testing.T, h http.Handler, path, original string, wakes *int) {
	for _, field := range []string{"", `,"human_wait":null`, `,"human_wait":""`, `,"human_wait":"0s"`, `,"human_wait":"-1s"`, `,"human_wait":"bad"`, `,"human_wait":20`, `,"human_wait":"999999999999999999999h"`} {
		body := `{"max_parallel_tasks":4,"compaction_percent":80,"run_idle_timeout":"30m"` + field + `}`
		if r := consolePost(h, "/settings/limits", body); r.Code != 400 {
			t.Fatal(body, r.Code, r.Body)
		}
		if after := readFileString(t, path); after != original || *wakes != 1 {
			t.Fatal("invalid human wait changed file or woke engine", body, after, *wakes)
		}
	}
	for _, body := range []string{
		`{"human_wait":"20m","max_parallel_tasks":4,"compaction_percent":49,"run_idle_timeout":"30m"}`, `{"human_wait":"20m","max_parallel_tasks":4,"compaction_percent":96,"run_idle_timeout":"30m"}`,
		`{"human_wait":"20m","max_parallel_tasks":4,"compaction_percent":80.5,"run_idle_timeout":"30m"}`, `{"human_wait":"20m","max_parallel_tasks":4,"compaction_percent":null,"run_idle_timeout":"30m"}`,
		`{"human_wait":"20m","max_parallel_tasks":4,"run_idle_timeout":"30m"}`, `{"human_wait":"20m","max_parallel_tasks":0,"compaction_percent":80,"run_idle_timeout":"30m"}`,
		`{"human_wait":"20m","max_parallel_tasks":4,"compaction_percent":80}`, `{"human_wait":"20m","max_parallel_tasks":4,"compaction_percent":80,"run_idle_timeout":null}`,
		`{"human_wait":"20m","max_parallel_tasks":4,"compaction_percent":80,"run_idle_timeout":"1h","run_idle_timeout":null}`,
		`{"human_wait":"20m","max_parallel_tasks":4,"compaction_percent":80,"run_idle_timeout":"0"}`, `{"human_wait":"20m","max_parallel_tasks":4,"compaction_percent":80,"run_idle_timeout":"-1s"}`,
		`{"human_wait":"20m","max_parallel_tasks":4,"compaction_percent":80,"run_idle_timeout":"bad"}`, `{"human_wait":"20m","max_parallel_tasks":4,"compaction_percent":80,"run_idle_timeout":42}`,
	} {
		if r := consolePost(h, "/settings/limits", body); r.Code != 400 {
			t.Fatal(body, r.Code, r.Body)
		}
		if after := readFileString(t, path); after != original || *wakes != 1 {
			t.Fatal("invalid input changed file or woke engine", body, after, *wakes)
		}
	}
}

func limitsSaveFailure(t *testing.T, h http.Handler, path string, wakes *int) {
	writeTestFile(t, path, `{"cache":{"chat_minutes":0}}`)
	if r := consolePost(h, "/settings/limits", `{"human_wait":"20m","max_parallel_tasks":2,"compaction_percent":50,"run_idle_timeout":"30m"}`); r.Code != 500 {
		t.Fatal(r.Code, r.Body)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != `{"cache":{"chat_minutes":0}}` {
		t.Fatal("failed validation published file", string(data), err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if r := consolePost(h, "/settings/limits", `{"human_wait":"20m","max_parallel_tasks":2,"compaction_percent":50,"run_idle_timeout":"30m"}`); r.Code != 500 {
		t.Fatal(r.Code, r.Body)
	}
	if *wakes != 1 {
		t.Fatal("failed save woke engine", *wakes)
	}
}

func limitsConsole(t *testing.T) (string, *store.Store, *consoleControl, http.Handler) {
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
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	signals := newConsoleSignals(context.Background())
	c := newConsoleControl(context.Background(), dir, "127.0.0.1:1234", signals)
	c.wakeEngine = func(string, string) { t.Error("unexpected wake") }
	return dir, s, c, uiHandlerControl(s, dir, "127.0.0.1:1234", "127.0.0.1:1234", signals, c)
}
