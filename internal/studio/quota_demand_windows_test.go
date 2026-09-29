//go:build theora_fixture && windows

package studio

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestQuotaAdmissionDoesNotPollWithoutCallFailure(t *testing.T) {
	s, c, _ := productionRouteSetup(t, false)
	UseCodexFixtureTransport(s, &http.Client{Transport: codexKeysRoundTrip(func(*http.Request) (*http.Response, error) {
		t.Error("quota age triggered a provider query without a failed call")
		return nil, errors.New("unexpected quota query")
	})})
	if err := s.quotaAvailable(t.Context(), SelectionCommand{Run: c.Run}, c.Prepared, time.Now().Add(24*time.Hour)); err != nil {
		t.Fatal("quota age blocked normal use", err)
	}
}

func TestQuotaExhaustionRefreshesAllAccountsAndRejoinsEarly(t *testing.T) {
	s, c, out := quotaFailedCallFixture(t)
	recovered, observed := observedAccount(t, s, "recovered", "second-workspace")
	old := observed.Quota
	old.Revision = "previously-exhausted"
	old.ObservedAt = time.Now()
	old.Windows[0].UsedPercent = new(100.0)
	old.Windows[0].ResetAt = time.Now().Add(24 * time.Hour)
	if err := s.recordQuota(t.Context(), old); err != nil {
		t.Fatal(err)
	}
	third, _ := observedAccount(t, s, "third", "third-workspace")
	reads := map[string]int{}
	client := observationClient(t, nil)
	base := client.Transport
	client.Transport = codexKeysRoundTrip(func(r *http.Request) (*http.Response, error) {
		workspace := r.Header.Get("ChatGPT-Account-ID")
		body := productionCatalogFixture
		if r.URL.String() == codexQuotaSource {
			reads[workspace]++
			used := 0
			if workspace == "workspace" {
				used = 100
			}
			body = fmt.Sprintf(`{"rate_limit":{"primary_window":{"used_percent":%d,"limit_window_seconds":18000,"reset_at":%d}}}`, used, time.Now().Add(time.Hour).Unix())
		} else if r.URL.String() != codexModelsSource {
			return base.RoundTrip(r)
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})
	UseCodexFixtureTransport(s, client)
	command := SelectionCommand{Lane: c.Lane, Run: c.Run, Invocation: "next", Dispatch: "next-http"}
	err := s.quotaAvailable(t.Context(), command, c.Prepared, time.Now())
	if !slices.Contains(selectionFailureReasons(err), "quota_unavailable") {
		t.Fatal("source exhaustion missing", err)
	}
	for _, workspace := range []string{"workspace", "second-workspace", "third-workspace"} {
		if reads[workspace] != 1 {
			t.Fatal("connected account not refreshed exactly once", reads)
		}
	}
	for _, account := range []AccountSnapshot{recovered, third} {
		status, err := s.quotaStatus(t.Context(), c.Run, account.Spec.QuotaGroup, time.Now())
		if err != nil || status != "" {
			t.Fatal("event reset did not restore account", status, err)
		}
	}
	reopened, err := OpenStore(t.Context(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	UseCodexFixtureTransport(reopened, &http.Client{Transport: codexKeysRoundTrip(func(*http.Request) (*http.Response, error) {
		t.Error("same error queried again")
		return nil, errors.New("unexpected query")
	})})
	_ = reopened.quotaAvailable(t.Context(), command, c.Prepared, time.Now())
	original, err := reopened.DispatchEvidence(t.Context(), c.Lane, c.Run, out.Dispatch)
	if err != nil || original.Status != 429 || original.Invocation.NoDispatch {
		t.Fatal("original response changed", err)
	}
}

func TestQuotaRemainingAfterErrorDoesNotPollOtherAccounts(t *testing.T) {
	s, c, _ := quotaFailedCallFixture(t)
	observedAccount(t, s, "other", "other-workspace")
	reads := 0
	UseCodexFixtureTransport(s, observationClient(t, func(r *http.Request) {
		if r.URL.String() == codexQuotaSource {
			reads++
		}
	}))
	command := SelectionCommand{Lane: c.Lane, Run: c.Run, Invocation: "next", Dispatch: "next-http"}
	if err := s.quotaAvailable(t.Context(), command, c.Prepared, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := s.quotaAvailable(t.Context(), command, c.Prepared, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if reads != 1 {
		t.Fatal("non-exhaustion polled accounts", reads)
	}
}
