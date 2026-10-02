package studio

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestQuotaStale(t *testing.T) {
	for _, dimension := range []string{"generation", "credential", "configuration", "principal"} {
		t.Run(dimension, func(t *testing.T) {
			_, s, c := oauthDispatchFixture(t)
			old := seedDispatchQuota(t, s, c.Prepared)
			before := quotaRowCount(t, s)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				a := c.Prepared
				a.Revision++
				switch dimension {
				case "generation":
					a.AuthGeneration++
				case "credential":
					a.CredentialRevision += "-new"
				case "configuration":
					a.ConfigurationRevision++
				case "principal":
					a.PrincipalRef += "-new"
				}
				raw, _ := json.Marshal(a)
				if _, err := s.db.Exec(`INSERT INTO studio_accounts VALUES(?,?,?,?,?)`, a.ID, a.Revision, "quota-stale-fixture", raw, raw); err != nil {
					t.Error(err)
				}
				quotaHeaders(w.Header(), "primary", "90", time.Now().Add(time.Hour))
				fmt.Fprint(w, codecStream())
			}))
			defer server.Close()
			e := NewCodexExecutor(s)
			e.transport.endpoint = server.URL
			out, err := e.Dispatch(t.Context(), c)
			if err != nil || out.OAuth.Quota == nil || *out.OAuth.Quota.Binding != *old.Binding {
				t.Fatal("canonical response binding lost", err)
			}
			if accountUsage(t, s, c.Prepared.ID) != nil {
				t.Fatal("stale response became current usage")
			}
			if err = s.projectDispatchQuota(t.Context(), out.Dispatch); err == nil {
				t.Fatal("stale binding accepted")
			}
			if quotaRowCount(t, s) != before {
				t.Fatal("stale quota row inserted")
			}
			assertOAuthBudgetReceipt(t, s, c, true, false)
		})
	}
}

func TestQuotaTwoAccounts(t *testing.T) {
	_, s, first := oauthDispatchFixture(t)
	// Shared workspace does not permit one account's response to update its alias.
	b, observations := observedAccount(t, s, "two")
	observations.Catalog.Revision = "second-model-catalog"
	observations.Catalog.Models[0].ID = "second-model"
	if err := s.recordCatalog(t.Context(), observations.Catalog); err != nil {
		t.Fatal(err)
	}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		percent := "25"
		if calls == 2 {
			percent = "80"
		}
		quotaHeaders(w.Header(), "primary", percent, time.Now().Add(time.Hour))
		fmt.Fprint(w, codecStream())
	}))
	defer server.Close()
	e := NewCodexExecutor(s)
	e.transport.endpoint = server.URL
	if _, err := e.Dispatch(t.Context(), first); err != nil {
		t.Fatal("first", err)
	}
	second := quotaSecondCall(t, s, first, b)
	if out, err := e.Dispatch(t.Context(), second); err != nil {
		t.Fatalf("second: %v; dispatch=%s status=%d calls=%d", err, out.Dispatch, out.Status, calls)
	}
	aUsage, bUsage := accountUsage(t, s, first.Prepared.ID), accountUsage(t, s, b.ID)
	if aUsage == nil || bUsage == nil || *aUsage.Windows[0].UsedPercent != 25 || *bUsage.Windows[0].UsedPercent != 80 || calls != 2 {
		t.Fatal("account quota crossed binding", aUsage, bUsage, calls)
	}
}

func quotaSecondCall(t *testing.T, s *Store, c CodexDispatchCommand, a AccountSnapshot) CodexDispatchCommand {
	t.Helper()
	ctx := t.Context()
	m, err := s.Manifest(ctx, c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	var material map[string]any
	if err = json.Unmarshal(m.Admission.Crew, &material); err != nil {
		t.Fatal(err)
	}
	material["Route"].(map[string]any)["Model"] = "second-model"
	raw, _ := json.Marshal(material)
	crew, err := CaptureCrewMaterial(raw, sha256.Sum256(raw))
	if err != nil {
		t.Fatal(err)
	}
	origin := m.Admission.Origin
	work := *origin.WorkExecution
	origin.WorkExecution = &work
	origin.WorkExecution.RunID += "-second"
	origin.WorkExecution.WorkUnit += "-second"
	origin.WorkExecution.ContextKey += "-second"
	origin.WorkExecution.SessionPurpose += "-second"
	origin.WorkExecution.WorkflowRun += "-second"
	facts := *origin.WorkExecution.Material
	facts.WorkUnit, _ = json.Marshal(map[string]string{"ID": origin.WorkExecution.WorkUnit})
	origin.WorkExecution.Material = &facts
	next, err := admitSessionFixture(s, ctx, AdmissionCommand{Lane: c.Lane, Origin: origin, Crew: crew, Execution: m.Admission.Execution, ContextView: "second-view", Budget: m.Admission.Budget})
	if err != nil {
		t.Fatal("second admission", err)
	}
	invocation := fmt.Sprintf("%s-inv-1", next.ID)
	selected, _, err := s.SelectCall(ctx, SelectionCommand{Lane: c.Lane, Run: next.ID, Invocation: invocation, Dispatch: invocation + "-http"})
	if err != nil || selected.Binding.Route.Account != string(a.ID) {
		t.Fatal("second account not selected", err)
	}
	request, err := s.ComposeCodexRequest(ctx, c.Lane, next.ID, selected, CodexRequestInput{Content: []InvocationContent{{ID: "user", Kind: "text", Role: "user", Text: "review"}}})
	if err != nil {
		t.Fatal(err)
	}
	view, err := s.ComposeInvocationContext(ctx, InvocationContextCommand{Lane: c.Lane, Run: next.ID, Checkpoint: "second-checkpoint", RemainingWork: "work", Request: request})
	if err != nil || view.State != "ready" {
		t.Fatal("second context", err)
	}
	if err = s.authorizeInvocationRequest(ctx, c.Lane, next.ID, *view.Invocation); err != nil {
		t.Fatal("second invocation binding", err)
	}
	if err = s.authorizeCodexRoute(ctx, c.Lane, next.ID, *view.Invocation); err != nil {
		t.Fatal("second route binding", err)
	}
	prepared, err := s.Account(ctx, a.ID)
	if err != nil || prepared.CredentialRevision != selected.CredentialRevision {
		t.Fatal("second prepared grant", err)
	}
	return CodexDispatchCommand{Lane: c.Lane, Run: next.ID, Selection: selected.ID, Prepared: prepared, Request: *view.Invocation, ContextView: view.ID}
}
