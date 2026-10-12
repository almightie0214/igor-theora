package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
)

func TestRunJudgeFailsOpen(t *testing.T) {
	root := t.TempDir()
	cfg := config.Default(root, filepath.Join(root, "roles"))
	judge := runJudge(cfg).(liveJudge)
	if judge.settings.Provider != "typesafe" || judge.settings.Model != "jev-latest" {
		t.Fatalf("default judge: %+v", judge.settings)
	}
	name := filepath.Join(root, ".theora", "config", "typesafe-auth.json")
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{"", `{"api_key":""}`, `{"api_key":"  "}`, `not-json-secret`} {
		if body != "" {
			writeTestFile(t, name, body)
		}
		if judge.Ready() {
			t.Fatalf("ready without a key: %q", body)
		}
	}
	if _, _, err := judge.Nouls(context.Background(), "s", nil); !errors.Is(err, engine.ErrJudgeOff) {
		t.Fatal("keyless Nouls", err)
	}
	if _, _, _, err := judge.Choice(context.Background(), "s", codex.JudgeChoice{}); !errors.Is(err, engine.ErrJudgeOff) {
		t.Fatal("keyless Choice", err)
	}
	writeTestFile(t, name, `{"api_key":"test-key"}`)
	first := judge.Revision()
	if !judge.Ready() || judgeClient(judge).Key != "test-key" || strings.Contains(first, "test-key") {
		t.Fatalf("key: %v %q", judge.Ready(), first)
	}
	writeTestFile(t, name, `{"api_key":"other-key"}`)
	if judge.Revision() == first || judgeClient(judge).Key != "other-key" {
		t.Fatal("key change not read live")
	}
	checkJudgeToggle(t, cfg, judge, name)
}

// checkJudgeToggle: judge.json off stops judging, on (or unreadable) resumes,
// and a judge.url server needs no key.
func checkJudgeToggle(t *testing.T, cfg config.Config, judge liveJudge, name string) {
	toggle := filepath.Join(filepath.Dir(name), "judge.json")
	for _, c := range []struct {
		body string
		want bool
	}{{`{"enabled":false}`, false}, {`{}`, true}, {`not-json`, true}, {`{"enabled":true}`, true}} {
		body, want := c.body, c.want
		writeTestFile(t, toggle, body)
		if judge.Ready() != want || judgeEnabled(cfg.Project.Path) != want {
			t.Fatalf("toggle %s: ready=%v", body, judge.Ready())
		}
	}
	if err := os.Remove(name); err != nil {
		t.Fatal(err)
	}
	cfg.Judge = &config.Judge{Provider: "typesafe", Model: "jev-test", URL: "http://127.0.0.1:8080/systemone"}
	local := runJudge(cfg).(liveJudge)
	if !local.Ready() || judgeClient(local).Key != "" || judgeClient(local).Model != "jev-test" {
		t.Fatal("local server without key")
	}
}

func TestRunStartsWithoutJudgeKey(t *testing.T) {
	dir := gitProject(t)
	cfg, err := config.Load(filepath.Join(dir, ".theora", "config", "theora.json"))
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	role := config.Role{Provider: "xai", Model: "grok-4.7", Effort: "high"}
	cfg.Roles = config.Roles{Implementer: role, Reviewer: role, Maestro: role, Briefer: role, Designer: role}
	writeTestFile(t, filepath.Join(dir, ".theora", "config", "xai-auth.json"), `{"provider":"xai","access_token":"test","refresh_token":"test","expires_at":"2099-01-01T00:00:00Z"}`)
	deps, closeDeps, err := localRunDeps(t, context.Background(), cfg, logger)
	if err != nil {
		t.Fatalf("missing judge key blocked startup: %v", err)
	}
	defer closeDeps()
	if judge, ok := deps.Judge.(liveJudge); !ok || judge.Ready() || deps.JudgeSettings.Model != "jev-latest" {
		t.Fatalf("startup judge: %#v %+v", deps.Judge, deps.JudgeSettings)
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

func judgeClient(j liveJudge) codex.Judge {
	c, _ := j.client()
	return c
}

// TestJudgeErrorCarriesKeyRevision: a failed request names the key it was sent
// with (not the key text), and the HTTP status stays readable.
func TestJudgeErrorCarriesKeyRevision(t *testing.T) {
	root := t.TempDir()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusUnauthorized) }))
	defer server.Close()
	cfg := config.Default(root, filepath.Join(root, "roles"))
	cfg.Judge = &config.Judge{Provider: "typesafe", Model: "jev-test", URL: server.URL}
	writeTestFile(t, filepath.Join(root, ".theora", "config", "typesafe-auth.json"), `{"api_key":"sent-key"}`)
	_, _, err := runJudge(cfg).Nouls(context.Background(), "s", []codex.JudgeQuestion{{ID: "q", Instructions: "q"}})
	var keyed interface{ KeyRevision() string }
	var status *codex.JudgeStatusError
	if !errors.As(err, &keyed) || keyed.KeyRevision() != keyRevision("sent-key") || !errors.As(err, &status) || status.Status != http.StatusUnauthorized || strings.Contains(err.Error(), "sent-key") {
		t.Fatalf("judge error: %v", err)
	}
}
