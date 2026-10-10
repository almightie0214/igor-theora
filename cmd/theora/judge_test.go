package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
)

func TestRunRequiresJudgeKey(t *testing.T) {
	root := t.TempDir()
	cfg := config.Default(root, filepath.Join(root, "roles"))
	cfg.Judge = &config.Judge{Provider: "typesafe", Model: "jev-test"}
	name := filepath.Join(root, ".theora", "config", "typesafe-auth.json")
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{"", `{"api_key":""}`, `{"api_key":"  "}`, `not-json-secret`} {
		if body != "" {
			if err := os.WriteFile(name, []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
		}
		code, err := startRun(context.Background(), cfg, arguments{}, io.Discard, io.Discard, nil, nil)
		if code != 2 || err == nil || !strings.Contains(err.Error(), "typesafe-auth.json") || strings.Contains(err.Error(), "not-json-secret") {
			t.Fatalf("exit=%d err=%v", code, err)
		}
	}
	checkJudgeKeyModes(t, cfg, name)
}

func checkJudgeKeyModes(t *testing.T, cfg config.Config, name string) {
	cfg.Judge.URL = "http://127.0.0.1:8080/systemone"
	if err := os.Remove(name); err != nil {
		t.Fatal(err)
	}
	judge, err := runJudge(cfg)
	if err != nil || judge.(codex.Judge).Key != "" {
		t.Fatalf("optional key: %v, %v", judge, err)
	}
	if err := os.WriteFile(name, []byte(`{"api_key":"test-key"}`), 0600); err != nil {
		t.Fatal(err)
	}
	judge, err = runJudge(cfg)
	if err != nil || judge.(codex.Judge).Key != "test-key" {
		t.Fatalf("local auth: %v", err)
	}
	cfg.Judge.URL = ""
	judge, err = runJudge(cfg)
	if err != nil || judge.(codex.Judge).Key != "test-key" {
		t.Fatalf("required auth: %v", err)
	}
	cfg.Judge = nil
	judge, err = runJudge(cfg)
	if err != nil || judge != nil {
		t.Fatalf("disabled: %v, %v", judge, err)
	}
}

func TestRunJudgeKeyStartup(t *testing.T) {
	dir := gitProject(t)
	cfg, err := config.Load(filepath.Join(dir, ".theora", "config", "theora.json"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Judge = &config.Judge{Provider: "typesafe", Model: "jev-test"}
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	code, err := runChild(context.Background(), dir, runEngine(context.Background(), cfg, logger, runDeps, "127.0.0.1:0"))
	if code != 2 || err != errRunJudgeKey {
		t.Fatalf("child missing key: %d %v", code, err)
	}
	cfg.Judge.URL = "http://127.0.0.1:8080/systemone"
	role := config.Role{Provider: "xai", Model: "grok-4.7", Effort: "high"}
	cfg.Roles = config.Roles{Implementer: role, Reviewer: role, Maestro: role, Briefer: role}
	writeTestFile(t, filepath.Join(dir, ".theora", "config", "xai-auth.json"), `{"provider":"xai","access_token":"test","refresh_token":"test","expires_at":"2099-01-01T00:00:00Z"}`)
	deps, closeDeps, err := localRunDeps(t, context.Background(), cfg, logger)
	if err != nil {
		t.Fatalf("local judge without key blocked startup: %v", err)
	}
	defer closeDeps()
	if deps.Judge == nil {
		t.Fatal("startup omitted configured judge")
	}
	if deps.Judge.(codex.Judge).Key != "" {
		t.Fatal("unexpected key")
	}
}

func TestInitOmitsJudge(t *testing.T) {
	root := t.TempDir()
	code, _, stderr := invoke(t, root, "init")
	if code != 0 {
		t.Fatal(code, stderr)
	}
	name := filepath.Join(root, ".theora", "config", "theora.json")
	data, err := os.ReadFile(name)
	if err != nil || strings.Contains(string(data), `"judge"`) {
		t.Fatalf("init config: %s, %v", data, err)
	}
}
