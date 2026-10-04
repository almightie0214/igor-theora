//go:build theora_fixture && windows

package bridge

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/almightie0214/igor-theora/internal/studio"
)

// Produce the operational shape through real dispatch settlement: a checkpoint,
// an empty HTTP response with durable retry disposition, then a native process.
func installStoppedRetryProcessModel(t *testing.T, f *sessionFixture, next http.HandlerFunc) {
	t.Helper()
	var count atomic.Int32
	model := httptest.NewServer(projectBudgetModel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch count.Add(1) {
		case 1:
			fmt.Fprint(w, developmentStream("", "workspace_read", `{"path":"source.txt"}`))
		case 2:
			w.WriteHeader(http.StatusOK)
		case 3:
			executable := filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe")
			arguments, _ := json.Marshal(map[string]any{"executable": executable, "args": []string{"/d", "/c", "echo started>process-started.txt & %SystemRoot%\\System32\\ping.exe -n 120 127.0.0.1 >nul"}})
			fmt.Fprint(w, developmentStream("", "process_run", string(arguments)))
		default:
			next(w, r)
		}
	}), nil))
	t.Cleanup(model.Close)
	wire := newProductionWireFixture(t)
	studio.UseCodexFixtureTransport(f.server.runtime.agents.store, &http.Client{Transport: developmentWire{wire, model.Client(), model.URL}})
	f.server.runtime.agents = newAgentRuntime(f.server.runtime.root)
}

func assertStoppedRetryPrefix(t *testing.T, f *sessionFixture, m studio.RunManifest) {
	t.Helper()
	var checkpoint, retries, empty int
	err := f.server.runtime.database.QueryRow(`SELECT
 (SELECT count(*) FROM studio_progress WHERE run_id=?),
 (SELECT count(*) FROM studio_http_responses WHERE dispatch=? AND kind='retry_disposition'),
 (SELECT count(*) FROM studio_http_responses WHERE dispatch=? AND kind='response' AND coalesce(json_array_length(evidence,'$.OAuth.Events'),0)=0)`,
		m.ID, string(m.ID)+"-inv-2-http", string(m.ID)+"-inv-2-http").Scan(&checkpoint, &retries, &empty)
	if err != nil || checkpoint == 0 || retries != 1 || empty != 1 {
		t.Fatal("missing real checkpoint/retry/empty response history", checkpoint, retries, empty, err)
	}
}
