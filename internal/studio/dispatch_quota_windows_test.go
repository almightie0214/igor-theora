package studio

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func seedDispatchQuota(t *testing.T, s *Store, a AccountSnapshot) QuotaObservation {
	t.Helper()
	h := http.Header{}
	now := time.Now().UTC()
	quotaHeaders(h, "primary", "10", now.Add(3*time.Hour))
	quotaHeaders(h, "secondary", "20", now.Add(24*time.Hour))
	q := decodeCodexQuotaHeaders(h, now)
	q.Revision, q.Source = "seed-"+string(a.ID), codexQuotaSource
	q.Scope = ObservationScope{"openai", "oauth", CodexProfile().Endpoint, a.PrincipalRef}
	q.Binding = &ObservationBinding{Grant: GrantBinding{Account: a.ID, PrincipalRef: a.PrincipalRef, AuthGeneration: a.AuthGeneration, CredentialRevision: a.CredentialRevision}, ConfigurationRevision: a.ConfigurationRevision}
	if err := s.recordQuota(t.Context(), *q); err != nil {
		t.Fatal(err)
	}
	return *q
}

func accountUsage(t *testing.T, s *Store, id AccountID) *OperatorAccountUsage {
	t.Helper()
	accounts, err := s.OperatorAccounts(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range accounts {
		if a.ID == id {
			return a.Usage
		}
	}
	t.Fatal("account missing")
	return nil
}

func TestQuotaDispatch(t *testing.T) {
	for _, mode := range []string{"both", "primary", "secondary", "none", "partial", "invalid", "429"} {
		t.Run(mode, func(t *testing.T) {
			_, s, c := oauthDispatchFixture(t)
			old := seedDispatchQuota(t, s, c.Prepared)
			reset := time.Now().UTC().Add(4 * time.Hour).Truncate(time.Second)
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.Header().Set("X-Private-Diagnostic", "fixture-private-header")
				w.Header().Set("Authorization", "fixture-private-response-auth")
				if mode != "none" && mode != "secondary" {
					quotaHeaders(w.Header(), "primary", "0", reset)
				}
				if mode == "both" || mode == "secondary" || mode == "429" {
					quotaHeaders(w.Header(), "secondary", "75.5", reset)
				}
				if mode == "partial" {
					w.Header().Del("x-codex-primary-reset-at")
				}
				if mode == "invalid" {
					w.Header().Set("x-codex-primary-used-percent", "NaN")
				}
				if mode == "429" {
					w.WriteHeader(429)
					fmt.Fprint(w, `{"error":{"type":"usage_limit_reached","message":"fixture-private-body"}}`)
					return
				}
				fmt.Fprint(w, codecStream())
			}))
			defer server.Close()
			e := NewCodexExecutor(s)
			e.transport.endpoint = server.URL
			out, err := e.Dispatch(t.Context(), c)
			if (err != nil) != (mode == "429") || calls != 1 {
				t.Fatal("dispatch outcome", err, calls)
			}
			if mode == "429" {
				if out.Status != 429 || out.OAuth.HTTPError == nil || out.Invocation.NoDispatch {
					t.Fatal("canonical error lost")
				}
			} else if out.Invocation.Result.Terminal.Effect != "ended" {
				t.Fatal("completion lost")
			}
			assertDispatchQuotaWindows(t, s, c, out, old, reset, mode)
			before := quotaRowCount(t, s)
			if err = s.saveDispatch(t.Context(), out); err != nil {
				t.Fatal(err)
			}
			if quotaRowCount(t, s) != before {
				t.Fatal("replay duplicated quota")
			}
			assertQuotaPrivacy(t, s, c, out)
		})
	}
}

func quotaRowCount(t *testing.T, s *Store) int {
	t.Helper()
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_observations WHERE kind='quota'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func assertQuotaPrivacy(t *testing.T, s *Store, c CodexDispatchCommand, out DispatchEvidence) {
	t.Helper()
	canonical, _ := json.Marshal(out)
	usage, _ := json.Marshal(accountUsage(t, s, c.Prepared.ID))
	operation, err := s.CallOperationEvidence(t.Context(), c.Lane, c.Run, out.Dispatch)
	if err != nil {
		t.Fatal(err)
	}
	public, _ := json.Marshal(operation)
	var high int64
	if err = s.db.QueryRowContext(t.Context(), projectRunLogHighSQL, c.Lane.Room.Project).Scan(&high); err != nil {
		t.Fatal(err)
	}
	logs, err := s.ReplayRunLog(t.Context(), c.Lane, c.Run, 0, high, 1<<20)
	if err != nil || len(logs) == 0 {
		t.Fatal("run log privacy fixture", err)
	}
	logJSON, _ := json.Marshal(logs)
	for _, raw := range [][]byte{canonical, usage, public, logJSON} {
		for _, secret := range []string{"fixture-private-header", "fixture-private-response-auth", "fixture-private-body", "fixture-access", "x-codex-primary-used-percent", "Authorization"} {
			if strings.Contains(string(raw), secret) {
				t.Fatal("private HTTP material escaped")
			}
		}
	}
}

func TestQuotaCrash(t *testing.T) {
	path, s, c := oauthDispatchFixture(t)
	old := seedDispatchQuota(t, s, c.Prepared)
	if _, err := s.db.Exec(`CREATE TRIGGER quota_fault BEFORE INSERT ON studio_observations WHEN NEW.kind='quota' BEGIN SELECT RAISE(ABORT,'quota fixture fault'); END`); err != nil {
		t.Fatal(err)
	}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		quotaHeaders(w.Header(), "primary", "40", time.Now().Add(time.Hour))
		fmt.Fprint(w, codecStream())
	}))
	defer server.Close()
	e := NewCodexExecutor(s)
	e.transport.endpoint = server.URL
	out, err := e.Dispatch(t.Context(), c)
	if err != nil {
		t.Fatal("quota fault changed completion", err)
	}
	if quotaRowCount(t, s) != 2 {
		t.Fatal("fault did not block auxiliary insert")
	}
	if usage := accountUsage(t, s, c.Prepared.ID); usage == nil || !usage.ObservedAt.Equal(old.ObservedAt) {
		t.Fatal("fault hid cached quota")
	}
	assertOAuthBudgetReceipt(t, s, c, true, false)
	s.Shutdown()
	if err = s.db.Close(); err != nil {
		t.Fatal(err)
	}
	_, reopened := openJournal(t, path)
	if _, err = reopened.db.Exec(`DROP TRIGGER quota_fault`); err != nil {
		t.Fatal(err)
	}
	assertQuotaRecovery(t, reopened, e, c, out, &calls)
}

func assertQuotaRecovery(t *testing.T, reopened *Store, e *CodexExecutor, c CodexDispatchCommand, out DispatchEvidence, calls *int) {
	t.Helper()
	e.store = reopened
	saved, err := reopened.DispatchEvidence(t.Context(), c.Lane, c.Run, out.Dispatch)
	if err != nil || !reflect.DeepEqual(out, saved) {
		t.Fatal("response changed across crash", err)
	}
	usage := accountUsage(t, reopened, c.Prepared.ID)
	if usage == nil || *usage.Windows[0].UsedPercent != 40 || *usage.Windows[1].UsedPercent != 20 {
		t.Fatal("replay failed", usage)
	}
	before := quotaRowCount(t, reopened)
	if err = reopened.saveDispatch(t.Context(), saved); err != nil {
		t.Fatal(err)
	}
	if _, err = e.Dispatch(t.Context(), c); err == nil || *calls != 1 {
		t.Fatal("replay resent model call", calls, err)
	}
	if quotaRowCount(t, reopened) != before {
		t.Fatal("replay duplicated observation")
	}
	assertOAuthBudgetReceipt(t, reopened, c, true, false)
}

func assertDispatchQuotaWindows(t *testing.T, s *Store, c CodexDispatchCommand, out DispatchEvidence, old QuotaObservation, reset time.Time, mode string) {
	t.Helper()
	usage := accountUsage(t, s, c.Prepared.ID)
	wantP, wantS := 10.0, 20.0
	switch mode {
	case "both", "429":
		wantP, wantS = 0, 75.5
	case "primary":
		wantP = 0
	case "secondary":
		wantS = 75.5
	}
	if usage == nil || len(usage.Windows) != 2 || *usage.Windows[0].UsedPercent != wantP || *usage.Windows[1].UsedPercent != wantS {
		t.Fatal("windows", usage)
	}
	assertQuotaObservationTime(t, usage, out.OAuth.Quota, old.ObservedAt, reset, mode)
}

func assertQuotaObservationTime(t *testing.T, usage *OperatorAccountUsage, quota *QuotaObservation, old, reset time.Time, mode string) {
	t.Helper()
	valid := mode == "both" || mode == "primary" || mode == "secondary" || mode == "429"
	if valid {
		if !usage.ObservedAt.After(old) || quota == nil {
			t.Fatal("observation not advanced")
		}
		for _, w := range quota.Windows {
			if w.Duration != 5*time.Hour || !w.ResetAt.Equal(reset) {
				t.Fatal("units", w)
			}
		}
	} else if !usage.ObservedAt.Equal(old) || quota != nil {
		t.Fatal("invalid observation replaced cache")
	}
}
