package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
)

func caseConsoleRetrieval(t *testing.T) {
	testHome(t)
	project, _, c, h := writeConsole(t)
	wakes := 0
	c.wakeEngine = func(string, string) { wakes++ }
	writeTestFile(t, secretsFileIn("typesafe-auth.json"), `{"api_key":"good-key"}`)
	for _, row := range []struct {
		body, field string
		status      int
		want        config.Retrieval
	}{
		{`{"method":"decision"}`, "", 200, config.Retrieval{Method: "decision"}},
		{`{"method":"embedding","provider":"gemini"}`, "", 200, config.Retrieval{Method: "embedding", Provider: "gemini", Model: "gemini-embedding-001"}},
		{`{"method":"embedding","provider":"gemini","model":"custom"}`, "", 200, config.Retrieval{Method: "embedding", Provider: "gemini", Model: "custom"}},
		{`{"method":"embedding","provider":"local","model":"nomic-embed-text","url":"http://localhost:11434"}`, "", 200, config.Retrieval{Method: "embedding", Provider: "local", Model: "nomic-embed-text", URL: "http://localhost:11434"}},
		{`{"method":"unknown"}`, "retrieval.method", 400, config.Retrieval{}},
		{`{"method":"embedding"}`, "retrieval.provider", 400, config.Retrieval{}},
		{`{"method":"embedding","provider":"unknown"}`, "retrieval.provider", 400, config.Retrieval{}},
		{`{"method":"embedding","provider":"gemini","url":"http://localhost:11434"}`, "retrieval.url", 400, config.Retrieval{}},
		{`{"method":"embedding","provider":"gemini","model":" "}`, "retrieval.model", 400, config.Retrieval{}},
		{`{"method":"embedding","provider":"local","url":"http://localhost:11434"}`, "retrieval.model", 400, config.Retrieval{}},
		{`{"method":"embedding","provider":"local","model":"nomic","url":"file:///tmp/x"}`, "retrieval.url", 400, config.Retrieval{}},
		{`{"method":"embedding","provider":"local","model":"nomic","url":"http://user:secret@localhost:11434"}`, "retrieval.url", 400, config.Retrieval{}},
		{`{"method":"embedding","provider":"local","model":"nomic","url":"http://localhost:11434/#fragment"}`, "retrieval.url", 400, config.Retrieval{}},
		{`{"method":"decision","extra":1}`, "extra", 400, config.Retrieval{}},
		{`{"method":"decision","revision":"stale"}`, "", 409, config.Retrieval{}},
	} {
		t.Run(row.body, func(t *testing.T) {
			const original = `{"limits":{"max_parallel_tasks":7}}`
			writeTestFile(t, settingsPath(), original)
			revision := checkConsoleRetrievalResponse(t, servedConsoleText(t, h, "/api/settings"), config.Retrieval{Method: "decision"})
			var body consoleRow
			designOK(t, json.Unmarshal([]byte(row.body), &body))
			if body["revision"] == nil {
				body["revision"] = revision
			}
			before := wakes
			r := consolePost(h, "/retrieval/save", string(mustJSON(t, body)))
			compareEqual(t, r.Code, row.status)
			if row.status != 200 {
				compareEqual(t, []any{readFileString(t, settingsPath()), wakes}, []any{original, before})
				if row.field != "" && !strings.Contains(r.Body.String(), row.field) {
					t.Fatal("wrong rejection cause", r.Body)
				}
				return
			}
			cfg, err := config.Load(projectConfigPath(project))
			designOK(t, err)
			compareEqual(t, *cfg.Retrieval, row.want)
			compareEqual(t, cfg.Limits.MaxParallelTasks, 7)
			designOK(t, json.Unmarshal(r.Body.Bytes(), &body))
			compareEqual(t, []any{body["previous_revision"], body["revision"], wakes}, []any{revision, body["snapshot_revision"], before + 1})
			posted := checkConsoleRetrievalResponse(t, r.Body.String(), row.want)
			observed := checkConsoleRetrievalResponse(t, servedConsoleText(t, h, "/api/settings"), row.want)
			compareEqual(t, posted, observed)
		})
	}
}

func checkConsoleRetrievalResponse(t *testing.T, text string, want config.Retrieval) string {
	t.Helper()
	var value struct {
		Retrieval config.Retrieval `json:"retrieval"`
		Revision  string           `json:"revision"`
		Judge     struct {
			Unused []string `json:"unused"`
		} `json:"judge"`
	}
	designOK(t, json.Unmarshal([]byte(text), &value))
	compareEqual(t, value.Retrieval, want)
	unused := []string{}
	if want.Method == "embedding" {
		unused = []string{"lessons", "relevant_files", "memory"}
	}
	compareEqual(t, value.Judge.Unused, unused)
	if value.Revision == "" {
		t.Fatal("settings response missing revision")
	}
	return value.Revision
}
