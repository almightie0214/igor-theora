package studio

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

type codexChainFixture struct {
	t            *testing.T
	key          *rsa.PrivateKey
	mu           sync.Mutex
	paths        []string
	failMetadata bool
	refreshBody  string
	codeExpires  bool
}

func newCodexChainFixture(t *testing.T) (*codexChainFixture, *http.Client) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &codexChainFixture{t: t, key: key, refreshBody: `{"access_token":"new-access"}`}
	return f, &http.Client{Transport: codexKeysRoundTrip(f.roundTrip)}
}

func (f *codexChainFixture) roundTrip(r *http.Request) (*http.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.paths = append(f.paths, r.URL.String())
	body := ""
	switch r.URL.String() {
	case codexDiscoveryURL:
		if f.failMetadata {
			return nil, errors.New("fixture metadata lost")
		}
		body = codexDiscoveryFixture
	case codexJWKSURL:
		body = string(codexJWKSFixture(codexJWKFixture(&f.key.PublicKey)))
	case CodexProfile().Token:
		if r.GetBody != nil {
			f.t.Error("replayable token POST")
		}
		if r.Header.Get("Content-Type") == "application/json" {
			var fields map[string]string
			if json.NewDecoder(r.Body).Decode(&fields) != nil || fields["grant_type"] != "refresh_token" || fields["refresh_token"] != "refresh" {
				f.t.Error("refresh JSON contract")
			}
			body = f.refreshBody
		} else {
			if r.ParseForm() != nil || r.Form.Get("grant_type") != "authorization_code" {
				f.t.Error("code form contract")
			}
			fields := map[string]any{"access_token": "access", "refresh_token": "refresh", "id_token": signedCodexFixture(f.t, f.key, codexClaims(r.Form.Get("code")))}
			if f.codeExpires {
				fields["expires_in"] = 1
			}
			raw, _ := json.Marshal(fields)
			body = string(raw)
		}
	default:
		return nil, errors.New("unexpected destination")
	}
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func chainLogin(t *testing.T, s *Store, client *http.Client, subject string) AccountSnapshot {
	t.Helper()
	ctx := context.Background()
	op, err := s.CreateOAuthAccount(ctx, OperatorAccountCommand{Command: "create-" + subject, Name: subject})
	if err != nil {
		t.Fatal(err)
	}
	a, err := NewCodexAcquisition(s)
	if err != nil {
		t.Fatal(err)
	}
	a.wire.client = client // keys stay nil: full discovery -> JWKS -> token chain
	probe, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	a.address = probe.Addr().String()
	probe.Close()
	a.redirect = "http://" + a.address + "/auth/callback"
	defer a.Close()
	login, err := a.Begin(ctx, op.ID, op.Revision)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(login.URL)
	response, err := http.Get(a.redirect + "?state=" + u.Query().Get("state") + "&code=" + subject)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	waitCodexAttempt(t, a, login.ID, "activated")
	account, err := s.Account(ctx, op.ID)
	if err != nil {
		t.Fatal(err)
	}
	return account
}

func TestCodexProductionChainRestartAndRetention(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "chain.sqlite")
	db, s := openJournal(t, path)
	f, client := newCodexChainFixture(t)
	one, two := chainLogin(t, s, client, "one"), chainLogin(t, s, client, "two")
	if one.PrincipalRef == two.PrincipalRef || one.Spec.QuotaGroup != two.Spec.QuotaGroup {
		t.Fatal("principal/shared quota binding")
	}
	want := []string{codexDiscoveryURL, codexJWKSURL, CodexProfile().Token, codexDiscoveryURL, codexJWKSURL, CodexProfile().Token}
	if !reflect.DeepEqual(f.paths, want) {
		t.Fatal("metadata/token ordering", f.paths)
	}
	s.Shutdown()
	db.Close()
	db, s = openJournal(t, path)
	defer db.Close()
	wire := codexExchange{endpoint: CodexProfile().Token, client: client}
	fresh, err := s.prepareCodexGrant(ctx, one, false, wire)
	if err != nil || fresh.CredentialRevision != one.CredentialRevision || len(f.paths) != 6 {
		t.Fatal("unknown expiry acquired grant was needlessly refreshed", err)
	}
	next, err := s.prepareCodexGrant(ctx, one, true, wire)
	if err != nil || next.PrincipalRef != one.PrincipalRef || next.AuthGeneration != one.AuthGeneration || next.CredentialRevision == one.CredentialRevision {
		t.Fatal("refresh identity", err)
	}
	assertRetainedCodexPayload(t, s, next)
	unchanged, _ := s.Account(ctx, two.ID)
	if unchanged.CredentialRevision != two.CredentialRevision {
		t.Fatal("cross-account refresh")
	}
	assertMetadataRefreshUnknown(t, s, next, wire, f)
}

func assertRetainedCodexPayload(t *testing.T, s *Store, next AccountSnapshot) {
	t.Helper()
	plain, err := s.preparationPayload(context.Background(), next)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(plain)
	var payload codexGrantPayload
	if json.Unmarshal(plain, &payload) != nil || payload.Access != "new-access" || payload.Refresh != "refresh" || payload.Expiry != nil || payload.Subject != "one" {
		t.Fatal("retained verified grant contract")
	}
}

func assertMetadataRefreshUnknown(t *testing.T, s *Store, next AccountSnapshot, wire codexExchange, f *codexChainFixture) {
	t.Helper()
	f.failMetadata = true
	for range 2 {
		if _, err := s.prepareCodexGrant(context.Background(), next, true, wire); !errors.Is(err, ErrRefreshUnknown) {
			t.Fatal("metadata failure must preserve unknown", err)
		}
	}
	if len(f.paths) != 10 || f.paths[9] != codexDiscoveryURL {
		t.Fatal("unknown silently retried metadata/token", f.paths)
	}
}

func TestCodexProductionRefreshRejectsChangedIdentity(t *testing.T) {
	ctx := context.Background()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "identity.sqlite"))
	f, client := newCodexChainFixture(t)
	a := chainLogin(t, s, client, "one")
	raw, _ := json.Marshal(map[string]string{"access_token": "new-access", "id_token": signedCodexFixture(t, f.key, codexClaims("another"))})
	f.refreshBody = string(raw)
	if _, err := s.prepareCodexGrant(ctx, a, true, codexExchange{endpoint: CodexProfile().Token, client: client}); err == nil {
		t.Fatal("foreign identity committed")
	}
	if _, err := s.BindPreparedGrant(ctx, a); !errors.Is(err, ErrRefreshUnknown) {
		t.Fatal("foreign response cleared claim", err)
	}
}

func TestCodexProductionConcurrentRefreshWinner(t *testing.T) {
	for _, force := range []bool{false, true} {
		t.Run(map[bool]string{false: "expiry", true: "explicit"}[force], func(t *testing.T) { testProductionConcurrentRefresh(t, force) })
	}
}

func testProductionConcurrentRefresh(t *testing.T, force bool) {
	t.Helper()
	ctx := context.Background()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "winner.sqlite"))
	f, client := newCodexChainFixture(t)
	f.codeExpires = !force
	a := chainLogin(t, s, client, "one")
	wire := codexExchange{endpoint: CodexProfile().Token, client: client}
	var wg sync.WaitGroup
	results := make(chan AccountSnapshot, 12)
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := s.prepareCodexGrant(ctx, a, force, wire)
			if err != nil {
				t.Error(err)
			}
			results <- got
		}()
	}
	wg.Wait()
	close(results)
	winner := ""
	for got := range results {
		if winner != "" && winner != got.CredentialRevision {
			t.Fatal("different winners")
		}
		winner = got.CredentialRevision
	}
	if winner == a.CredentialRevision || len(f.paths) != 6 {
		t.Fatal("single refresh owner", f.paths)
	}
}
