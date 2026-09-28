//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestAccountObservationRefreshAfterConfiguration(t *testing.T) {
	api, token, rt := localAPIFixture(t, true)
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: newProductionWireFixture(t)})
	account, old := fixtureOperatorAccount(t, rt, "observation-refresh", 1)
	updated, err := rt.agents.store.ConfigureOAuthOperations(context.Background(), studio.OperatorAccountCommand{Command: "new-priority", ID: account.ID, ExpectedRevision: account.Revision}, account.Spec.Priority+1)
	if err != nil {
		t.Fatal(err)
	}
	current, err := rt.agents.store.Account(context.Background(), updated.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.ConfigurationRevision == old.Catalog.Binding.ConfigurationRevision {
		t.Fatal("fixture did not invalidate catalog binding")
	}
	query := localAccountObservationRequest{Project: "project", Account: account.ID}
	route := "/api/studio/accounts/observe"
	api.config.Administrator = false
	if w := localRequest(t, api, token, route, query); w.Code != 403 {
		t.Fatal("nonadmin observation", w.Code)
	}
	api.config.Administrator, api.config.Mutations = true, false
	if w := localRequest(t, api, token, route, query); w.Code != 403 {
		t.Fatal("read-only observation", w.Code)
	}
	api.config.Mutations = true
	got := localResult[struct {
		Project string
		Account studio.AccountID
		Catalog studio.CatalogObservation
		Quota   studio.QuotaObservation
	}](t, api, token, route, query)
	if got.Project != "project" || got.Account != account.ID || got.Catalog.Revision == old.Catalog.Revision || got.Catalog.Binding.ConfigurationRevision != current.ConfigurationRevision || got.Quota.Binding.ConfigurationRevision != current.ConfigurationRevision {
		t.Fatal("observation not rebound to current account")
	}
	after, err := rt.agents.store.Account(context.Background(), account.ID)
	if err != nil || after.Revision != current.Revision || after.Spec.Priority != account.Spec.Priority+1 {
		t.Fatal("observation changed account operation limits", err)
	}
	query.Project = "foreign"
	if w := localRequest(t, api, token, route, query); w.Code != 403 {
		t.Fatal("foreign Project observation", w.Code)
	}
}

func TestAccountObservationNativeBrowser(t *testing.T) {
	if os.Getenv("BROWSER_PATH") == "" {
		t.Skip("native browser not configured")
	}
	_, _, rt := localAPIFixture(t, true)
	wire := newProductionWireFixture(t)
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: wire})
	account, previous := fixtureOperatorAccount(t, rt, "native-observation", 1)
	config := resolvedTestConfig(t, filepath.Dir(rt.lease.file.Name()))
	if err := rt.Close(); err != nil {
		t.Fatal(err)
	}
	server, token, err := StartLocalAPI(context.Background(), config, LocalAPIConfig{Project: "project", Principal: "operator", AuthorityRevision: "test", Mutations: true, Administrator: true})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	studio.UseCodexFixtureTransport(server.runtime.agents.store, &http.Client{Transport: wire})
	input, _ := json.Marshal(map[string]string{"origin": server.Origin, "token": token, "account": string(account.ID), "previous": previous.Catalog.Revision})
	cmd := exec.Command("node", filepath.Join("..", "..", "web", "test-account-observation-browser.mjs"))
	cmd.Stdin = bytes.NewReader(input)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("native observation UI: %v %s", err, stderr.String())
	}
	if !json.Valid(stdout.Bytes()) {
		t.Fatal("invalid UI evidence")
	}
	if err := os.WriteFile(filepath.Join(os.Getenv("TASK_TMP"), "account-observation.json"), stdout.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
}
