package main

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func caseRunJudgeFailsOpen(t *testing.T) {
	root := t.TempDir()
	cfg := config.Default(root, filepath.Join(root, "roles"))
	judge := runJudge(cfg).(liveJudge)
	if judge.settings.Provider != "typesafe" || judge.settings.Model != "jev-preview" {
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
	checkJudgeFallback(t, cfg)
}

// checkJudgeFallback: a failing preview model is retried once as jev-latest
// with both requests counted; 401 and a failing jev-latest are not retried.
// An image request keeps that retry rule and carries the assets map with the
// danger-zone header, which a text request does not (§12.9).
func checkJudgeFallback(t *testing.T, cfg config.Config) {
	var models []string
	var assets bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model  string          `json:"model"`
			Assets json.RawMessage `json:"assets"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		models = append(models, body.Model)
		assets = len(body.Assets) > 0 && r.Header.Get("TypeSafe-Danger-Zone-Images") == "true"
		switch body.Model {
		case "jev-401":
			w.WriteHeader(401)
		case "jev-latest":
			_, _ = w.Write([]byte(`{"answers":{"q":{"noul":0.5}},"usage":{"input_tokens":7}}`))
		default:
			w.WriteHeader(400)
		}
	}))
	defer srv.Close()
	qs := []codex.JudgeQuestion{{ID: "q", Instructions: "?", True: "y", False: "n"}}
	images := map[string]codex.JudgeImage{"shot": {Format: "png", Data: []byte("png")}}
	for _, c := range []struct {
		model string
		want  []string
		ok    bool
	}{{"jev-preview", []string{"jev-preview", "jev-latest"}, true}, {"jev-401", []string{"jev-401"}, false}, {"jev-latest", []string{"jev-latest"}, true}} {
		for _, call := range []struct {
			state  any
			images map[string]codex.JudgeImage
		}{{"s", nil}, {map[string]string{"screen": "shot"}, images}} {
			models, assets = nil, false
			cfg.Judge = &config.Judge{Provider: "typesafe", Model: c.model, URL: srv.URL}
			answers, usage, err := runJudge(cfg).(liveJudge).NoulsImages(context.Background(), call.state, call.images, qs)
			if (err == nil) != c.ok || strings.Join(models, ",") != strings.Join(c.want, ",") || usage.Requests != len(c.want) || assets != (call.images != nil) || (c.ok && (answers["q"] != 0.5 || usage.InputTokens != 7)) {
				t.Fatalf("%s state=%v: models=%v assets=%v usage=%+v err=%v", c.model, call.state, models, assets, usage, err)
			}
		}
	}
}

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

func judgeClient(j liveJudge) codex.Judge {
	c, _ := j.client()
	return c
}
