package main

import (
	"encoding/json"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
)

func caseConsolePostedRevisions(t *testing.T) {
	for _, path := range []string{"/judge/settings", "/judge/cap", "/settings/roles"} {
		t.Run(path, func(t *testing.T) {
			testHome(t)
			project, _, control, handler := writeConsole(t)
			writeTestFile(t, settingsPath(), `{"judge":{"provider":"typesafe","model":"jev-preview","monthly_usd_cap":5},"roles":{"implementer":{"provider":"codex","model":"gpt-6.1-sol","effort":"high"}}}`)
			before, err := consoleSettings(project)
			designOK(t, err)
			body := consoleRow{"mode": "jev", "revision": before["revision"]}
			if path == "/judge/cap" {
				body = consoleRow{"monthly_usd_cap": 4, "revision": before["revision"]}
			} else if path == "/settings/roles" {
				body = consoleRow{"role": "implementer", "before": []config.Role{{Provider: "codex", Model: "gpt-6.1-sol", Effort: "high"}}, "entries": []config.Role{{Provider: "codex", Model: "gpt-6.1-sol", Effort: "low"}}}
			}
			var published, external string
			var editErr error
			control.wakeEngine = func(string, string) {
				settings, err := consoleSettings(project)
				if err != nil {
					editErr = err
					return
				}
				published = settings["revision"].(string)
				external, _, editErr = config.SaveJudgeCap(settingsPath(), 3, published)
			}
			response := consolePost(handler, path, string(mustJSON(t, body)))
			var result struct {
				Previous string `json:"previous_revision"`
				Posted   string `json:"revision"`
				Snapshot string `json:"snapshot_revision"`
			}
			designOK(t, json.Unmarshal(response.Body.Bytes(), &result))
			if editErr != nil || response.Code != 200 || result.Previous != before["revision"] || result.Posted != published || result.Snapshot != external || published == external {
				t.Fatal("write and later snapshot revisions were conflated", response.Code, result, published, external, editErr)
			}
			response = consolePost(handler, "/judge/cap", string(mustJSON(t, consoleRow{"monthly_usd_cap": 2, "revision": result.Posted})))
			cfg, err := config.ParseWith(settingsPath(), []byte("{}"), []byte(readFileString(t, settingsPath())))
			if response.Code != 409 || err != nil || cfg.Judge.MonthlyUSDCap != 3 {
				t.Fatal("posted revision bypassed an external edit", response.Code, cfg.Judge, err)
			}
		})
	}
}
