package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

func checkCreditDurability(t *testing.T, p *fileProvider, endpoint string) {
	t.Helper()
	original := readStateFile(t, p.statePath).Accounts["codex"]
	start := p.now()
	for _, elapsed := range []time.Duration{time.Hour, 25 * time.Hour} {
		now := start.Add(elapsed)
		p.now = func() time.Time { return now }
		completeTo(t, p, quotaRequest("codex", "fake-model"), "codex-2", "fake-model")
	}
	writeProviderLogin(t, p.files["codex"].path, "codex", "replacement", p.now().Add(48*time.Hour), p.now())
	completeTo(t, p, quotaRequest("codex", "fake-model"), "codex-2", "fake-model")
	p = newFileProviderAt(p.project, quietLogger(), p.now)
	p.wake = "invalid-test-address"
	p.latest = func(context.Context, string) (string, error) { return "", errors.New("offline") }
	for _, key := range []string{"codex", "codex-2"} {
		_, n, _ := accountNumberFromKey("codex", key)
		p.files[key] = &providerFile{path: filepath.Join(p.dir, accountFileName("codex", n, ".json"))}
		_, err := p.loadClient("codex", p.files[key])
		designOK(t, err)
		p.files[key].checked = p.now()
		switchClient(p, key, endpoint, nil)
	}
	completeTo(t, p, quotaRequest("codex", "fake-model"), "codex-2", "fake-model")
	if got := readStateFile(t, p.statePath).Accounts["codex"]; got != original {
		t.Fatal("credit hold changed across time, credentials or restart", original, got)
	}
}

func caseCreditOutcomePriority(t *testing.T) {
	for _, late := range []string{"success", "unsupported", "rejected", "credit after rejection"} {
		t.Run(late, func(t *testing.T) { checkCreditOutcomePriority(t, late) })
	}
}

func checkCreditOutcomePriority(t *testing.T, late string) {
	entered, release := make(chan struct{}), make(chan struct{})
	first, second := late, "credit"
	if late == "credit after rejection" {
		first, second = "credit", "rejected"
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Model string }
		_ = json.NewDecoder(r.Body).Decode(&req)
		if r.Header.Get("Authorization") != "Bearer codex" {
			sendCompleted(w)
			return
		}
		if req.Model == first {
			close(entered)
			<-release
		}
		switch req.Model {
		case "credit":
			w.WriteHeader(429)
			fmt.Fprint(w, `{"error":{"code":"insufficient_quota"}}`)
		case "unsupported":
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":{"message":"model is not supported"}}`)
		case "rejected":
			w.WriteHeader(403)
		default:
			sendCompleted(w)
		}
	}))
	defer srv.Close()
	released := false
	defer func() {
		if !released {
			close(release)
		}
	}()
	p := newFailureCauseProvider(t, srv.URL, true)
	ctx := contractContext(t)
	done := make(chan error, 1)
	go func() {
		_, err := p.Complete(ctx, quotaRequest("codex", first))
		done <- err
	}()
	awaitSignal(t, entered)
	_, err := p.Complete(ctx, quotaRequest("codex", second))
	designOK(t, err)
	before := readStateFile(t, p.statePath).Accounts["codex"]
	if late == "credit after rejection" && before.State != "rejected" {
		t.Fatal("fixture did not record rejection before credit", before)
	}
	close(release)
	released = true
	designOK(t, awaitSignal(t, done))
	after := readStateFile(t, p.statePath).Accounts["codex"]
	if late != "credit after rejection" && after != before || !creditExhausted(after) {
		t.Fatal("outcome priority lost credit hold", before, after)
	}
	checkCreditDurability(t, p, srv.URL)
}

func caseCreditRecordedOnce(t *testing.T) {
	credit := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/quota" {
			fmt.Fprint(w, `{"rate_limit":{},"credits":{"balance":"12","has_credits":true}}`)
		} else if credit {
			w.WriteHeader(429)
			fmt.Fprint(w, `{"error":{"code":"insufficient_quota"}}`)
		} else {
			sendCompleted(w)
		}
	}))
	defer srv.Close()
	p := newFailureCauseProvider(t, srv.URL, false)
	connectQuotaClient(p, "codex", srv.URL, nil)
	req := quotaRequest("codex", "fake-model")
	ctx := contractContext(t)
	resp, err := p.sendAccount(ctx, req, p.files["codex"], "codex", codex.TargetAccount{}, accountState{})
	if !creditExhausted(readStateFile(t, p.statePath).Accounts["codex"]) {
		t.Fatal("sendAccount did not record credit")
	}
	now := p.now().Add(time.Second)
	p.now = func() time.Time { return now }
	_, queryErr := p.quota(ctx, "codex")
	designOK(t, queryErr)
	if creditExhausted(readStateFile(t, p.statePath).Accounts["codex"]) {
		t.Fatal("fresh balance did not release hold")
	}
	_, scope := p.accountResult(ctx, "codex", "codex", req.Model, resp, err)
	if scope != "codex" || creditExhausted(readStateFile(t, p.statePath).Accounts["codex"]) {
		t.Fatal("accountResult resurrected the same credit failure")
	}
	credit = false
	completeTo(t, p, req, "codex", req.Model)
}

func caseAccountSwitchReason(t *testing.T) {
	for _, quota := range []bool{false, true} {
		t.Run(fmt.Sprint(quota), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { sendCompleted(w) }))
			defer srv.Close()
			p := newFailureCauseProvider(t, srv.URL, true)
			req := quotaRequest("codex", "fake-model")
			writeProviderOrder(t, p, `{"codex":["codex-2","codex"]}`, p.now())
			completeTo(t, p, req, "codex-2", req.Model)
			writeProviderOrder(t, p, `{"codex":["codex","codex-2"]}`, p.now().Add(time.Second))
			want := "order"
			if quota {
				seedQuota(p, "codex-2", "none", codex.QuotaWindow{Label: "week", UsedPercent: 100, ResetsAt: p.now().Add(time.Hour)})
				want = "quota"
			}
			var logs bytes.Buffer
			p.logger = slog.New(slog.NewJSONHandler(&logs, nil))
			completeTo(t, p, req, "codex", req.Model)
			found := false
			for _, line := range bytes.Split(logs.Bytes(), []byte("\n")) {
				var row map[string]any
				_ = json.Unmarshal(line, &row)
				if row["msg"] == "provider account switch" {
					found = true
					if row["reason"] != want || row["from"] != "codex-2" {
						t.Fatal("incorrect switch reason", row)
					}
				}
			}
			if !found {
				t.Fatal("missing switch log", logs.String())
			}
		})
	}
}

type accountLogSink func([]byte)

func (sink accountLogSink) Write(data []byte) (int, error) {
	sink(data)
	return len(data), nil
}

func checkRejectionRevision(t *testing.T, refreshOnly bool) {
	exchanges := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			exchanges++
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":"invalid_grant","error_description":"private detail"}`)
			return
		}
		sendCompleted(w)
	}))
	defer srv.Close()
	p := newAccountProvider(t, "codex", srv.URL)
	writeProviderLogin(t, p.files["codex"].path, "codex", "codex", p.now().Add(-time.Minute), p.now().Add(time.Hour))
	for _, key := range []string{"codex", "codex-2"} {
		switchClient(p, key, srv.URL, nil)
	}
	assertSwitchSuccess(t, p)
	state := readStateFile(t, p.statePath).Accounts["codex"]
	if state.State != "rejected" || state.AuthRevision == "" || state.AuthRevision != p.files["codex"].auth.Revision() {
		t.Fatal("exchange rejection lost credential revision", state)
	}
	assertSwitchSuccess(t, p)
	if exchanges != 1 {
		t.Fatal("same credentials were retried", exchanges)
	}
	data := replacementCredentials(t, p, refreshOnly)
	writeTestFile(t, p.files["codex"].path, string(data))
	stamp := p.now().Add(2 * time.Hour)
	designOK(t, os.Chtimes(p.files["codex"].path, stamp, stamp))
	result, err := p.Complete(contractContext(t), switchRequest())
	if err != nil || result.Account != "codex" || exchanges != 1 || p.state.Accounts["codex"].State != "active" {
		t.Fatal("new credential revision stayed rejected", result, err, exchanges)
	}
}

func replacementCredentials(t *testing.T, p *fileProvider, refreshOnly bool) []byte {
	t.Helper()
	auth := p.files["codex"].auth
	access := auth.AccessToken
	if !refreshOnly {
		access = "replacement-access"
	}
	data, err := json.Marshal(codex.Auth{Provider: "codex", AccessToken: access, RefreshToken: "replacement-refresh", AccountID: auth.AccountID, ExpiresAt: p.now().Add(time.Hour)})
	designOK(t, err)
	return data
}

func checkLateRejectionRevision(t *testing.T, refreshOnly bool) {
	var p *fileProvider
	var replacement []byte
	first := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if first {
			first = false
			// The request has already consumed X; publish Y before its rejection arrives.
			path := p.files["codex"].path
			if err := os.WriteFile(path, replacement, 0600); err != nil {
				t.Error(err)
			}
			stamp := p.now().Add(2 * time.Hour)
			if err := os.Chtimes(path, stamp, stamp); err != nil {
				t.Error(err)
			}
			w.WriteHeader(403)
			return
		}
		sendCompleted(w)
	}))
	defer srv.Close()
	p = newAccountProvider(t, "codex", srv.URL)
	for _, key := range []string{"codex", "codex-2"} {
		switchClient(p, key, srv.URL, nil)
	}
	replacement = replacementCredentials(t, p, refreshOnly)
	assertSwitchSuccess(t, p)
	if p.state.Accounts["codex"].State == "rejected" {
		t.Fatal("late X rejection blocked Y")
	}
	result, err := p.Complete(contractContext(t), switchRequest())
	if err != nil || result.Account != "codex" {
		t.Fatal("replacement not selected", result, err)
	}
}
