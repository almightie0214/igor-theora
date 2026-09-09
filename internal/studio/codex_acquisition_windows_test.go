package studio

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestCodexAcquisitionTwoAccounts(t *testing.T) {
	ctx := context.Background()
	db, s := openJournal(t, filepath.Join(t.TempDir(), "acquisition.sqlite"))
	defer db.Close()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	var challenge string
	token := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_ = r.ParseForm()
		digest := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		if base64.RawURLEncoding.EncodeToString(digest[:]) != challenge {
			t.Error("PKCE binding")
		}
		if r.Form.Get("grant_type") != "authorization_code" || r.Form.Get("client_id") != CodexProfile().ClientID {
			t.Error("exchange binding")
		}
		subject := r.Form.Get("code")
		if subject == "failure" {
			w.WriteHeader(400)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "access", "refresh_token": "refresh", "token_type": "Bearer", "expires_in": 3600, "id_token": signedCodexFixture(t, key, codexClaims(subject))})
	}))
	defer token.Close()
	probe, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := probe.Addr().String()
	_ = probe.Close()
	a := &CodexAcquisition{store: s, wire: codexExchange{endpoint: token.URL, keys: map[string]*rsa.PublicKey{"fixture": &key.PublicKey}}, attempts: map[string]*codexAttempt{}, address: address, redirect: "http://" + address + "/auth/callback", ttl: time.Second * 5}
	defer a.Close()
	var accounts []AccountSnapshot
	for _, name := range []string{"one", "two"} {
		account, err := s.PublishAccount(ctx, AccountCommand{Command: name, Spec: AccountSpec{Provider: "openai", Name: name, QuotaGroup: "org", Auth: AuthRequired, Active: true, Models: []string{"gpt-4.1-2025-04-14"}}})
		if err != nil {
			t.Fatal(err)
		}
		login, err := a.Begin(ctx, account.ID, account.Revision)
		if err != nil {
			t.Fatal(err)
		}
		parsed, _ := url.Parse(login.URL)
		challenge = parsed.Query().Get("code_challenge")
		// Begin has already bound the listener and a second bind cannot succeed.
		if l, e := net.Listen("tcp4", address); e == nil {
			l.Close()
			t.Fatal("unbound URL")
		}
		callback := a.redirect + "?state=" + parsed.Query().Get("state") + "&code=" + name
		response, e := http.Get(a.redirect + "?state=wrong&code=" + name)
		if e != nil {
			t.Fatal(e)
		}
		response.Body.Close()
		if response.StatusCode != 400 || calls.Load() != int32(len(accounts)) {
			t.Fatal("wrong state exchanged")
		}
		response, e = http.Get(callback)
		if e != nil {
			t.Fatal(e)
		}
		response.Body.Close()
		waitCodexAttempt(t, a, login.ID, "activated")
		_, _ = http.Get(callback)
		account, err = s.Account(ctx, account.ID)
		if err != nil || account.Spec.Auth != AuthReady {
			t.Fatal("not activated", err)
		}
		accounts = append(accounts, account)
	}
	if accounts[0].PrincipalRef == accounts[1].PrincipalRef || calls.Load() != 2 {
		t.Fatal("account isolation/replay")
	}
	assertCodexReconnect(t, a, accounts[0], &challenge)
	a.ttl = 5 * time.Second
	assertCodexLifecycleAfterBegin(t, a, accounts[0].ID, &challenge)
}

func assertCodexLifecycleAfterBegin(t *testing.T, a *CodexAcquisition, id AccountID, challenge *string) {
	t.Helper()
	ctx := context.Background()
	for _, action := range []string{"disable", "disconnect"} {
		old, err := a.store.Account(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		login, err := a.Begin(ctx, id, old.Revision)
		if err != nil {
			t.Fatal(err)
		}
		parsed, _ := url.Parse(login.URL)
		*challenge = parsed.Query().Get("code_challenge")
		changed, err := a.store.AccountLifecycle(ctx, AccountLifecycleCommand{Command: "after-begin-" + action, ID: id, ExpectedRevision: old.Revision, Action: action})
		if err != nil {
			t.Fatal(err)
		}
		response, err := http.Get(a.redirect + "?state=" + parsed.Query().Get("state") + "&code=one")
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		waitCodexAttempt(t, a, login.ID, "failed")
		current, err := a.store.Account(ctx, id)
		if err != nil || current.Spec.Active || current.Revision != changed.Revision || current.CredentialRevision != changed.CredentialRevision {
			t.Fatal("stale activation rewrote lifecycle", err)
		}
	}
}

func assertCodexReconnect(t *testing.T, a *CodexAcquisition, old AccountSnapshot, challenge *string) {
	ctx := context.Background()
	s := a.store
	for _, code := range []string{"failure", "different-principal"} {
		login, err := a.Begin(ctx, old.ID, old.Revision)
		if err != nil {
			t.Fatal(err)
		}
		parsed, _ := url.Parse(login.URL)
		*challenge = parsed.Query().Get("code_challenge")
		response, err := http.Get(a.redirect + "?state=" + parsed.Query().Get("state") + "&code=" + code)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		waitCodexAttempt(t, a, login.ID, "failed")
		got, _ := s.Account(ctx, old.ID)
		if got.CredentialRevision != old.CredentialRevision {
			t.Fatal("failed reconnect replaced grant")
		}
	}
	login, err := a.Begin(ctx, old.ID, old.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if a.Cancel(login.ID).State != "cancelled" {
		t.Fatal("cancel")
	}
	a.ttl = time.Millisecond * 10
	login, err = a.Begin(ctx, old.ID, old.Revision)
	if err != nil {
		t.Fatal(err)
	}
	waitCodexAttempt(t, a, login.ID, "timed_out")
	restarted := &CodexAcquisition{attempts: map[string]*codexAttempt{}}
	if restarted.Status(login.ID).State != "interrupted" {
		t.Fatal("restart resumed")
	}
}

func waitCodexAttempt(t *testing.T, a *CodexAcquisition, id, want string) {
	t.Helper()
	timeout := time.After(time.Second * 5)
	for {
		status := a.Status(id).State
		if status != "waiting" && status != "verifying" {
			if status != want {
				t.Fatalf("state %s want %s", status, want)
			}
			return
		}
		select {
		case <-timeout:
			t.Fatal("attempt stuck")
		case <-time.After(time.Millisecond):
		}
	}
}

func TestCodexCallbackValidation(t *testing.T) {
	redirect := "http://localhost:1455/auth/callback"
	for _, query := range []string{"state=x&code=c", "state=s&state=s&code=c", "state=s&code=c&code=d", "state=s&code=", "state=s&code=c&error=denied"} {
		req := httptest.NewRequest("GET", redirect+"?"+query, nil)
		if _, ok := codexCallback(req, "s", redirect); ok {
			t.Fatal("invalid callback accepted")
		}
	}
	req := httptest.NewRequest("GET", redirect+"?state=s&code=c", nil)
	if _, ok := codexCallback(req, "s", redirect); !ok {
		t.Fatal("valid callback rejected")
	}
	req.Host = "evil.example"
	if _, ok := codexCallback(req, "s", redirect); ok {
		t.Fatal("foreign host")
	}
}
