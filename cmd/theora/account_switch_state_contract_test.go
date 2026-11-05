package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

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
