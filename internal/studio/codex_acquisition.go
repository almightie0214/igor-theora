package studio

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"sync"
	"time"
)

// OAuthAttemptStatus contains no login material. Unknown IDs (including attempts
// lost on restart) are interrupted and can never resume a code exchange.
type OAuthAttemptStatus struct {
	ID      string
	State   string
	Account AccountID `json:",omitempty"`
}

// OAuthLogin is a one-time handoff, not a status/query or persistence DTO.
type OAuthLogin struct {
	ID  string
	URL string `json:"-"`
}

func (OAuthLogin) String() string   { return "[redacted]" }
func (OAuthLogin) GoString() string { return "[redacted]" }

type codexAttempt struct {
	status OAuthAttemptStatus
	cancel context.CancelFunc
	done   chan struct{}
}

// CodexAcquisition owns only the in-process login lifecycle. Bridge must scope
// commands to an authenticated operator. Close must be joined before Store shutdown.
type CodexAcquisition struct {
	mu                sync.Mutex
	store             *Store
	wire              codexExchange
	attempts          map[string]*codexAttempt
	address, redirect string
	ttl               time.Duration
	closed            bool
}

// NewCodexAcquisition uses the source-pinned public PKCE client. Beginning is not
// provider consent or inference admission. Only Windows has protected storage.
func NewCodexAcquisition(s *Store) (*CodexAcquisition, error) {
	if s == nil || runtime.GOOS != "windows" {
		return nil, ErrUnavailable
	}
	return &CodexAcquisition{store: s, wire: codexExchange{endpoint: CodexProfile().Token, client: s.codexClient(nil)},
		attempts: map[string]*codexAttempt{}, address: "127.0.0.1:1455",
		redirect: CodexProfile().Redirect, ttl: 5 * time.Minute}, nil
}

func oauthRandom() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", ErrUnavailable
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

// Begin binds the operator-approved revision to the exact activation snapshot.
// Later lifecycle writes remain fenced by activation's revision/generation CAS.
func (a *CodexAcquisition) Begin(ctx context.Context, account AccountID, expectedRevision uint64) (OAuthLogin, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed || len(a.attempts) >= 128 {
		return OAuthLogin{}, ErrUnavailable
	}
	old, err := a.loginTarget(ctx, account, expectedRevision)
	if err != nil {
		return OAuthLogin{}, err
	}
	id, err := oauthRandom()
	if err != nil {
		return OAuthLogin{}, err
	}
	state, err := oauthRandom()
	if err != nil {
		return OAuthLogin{}, err
	}
	verifier, err := oauthRandom()
	if err != nil {
		return OAuthLogin{}, err
	}
	listener, err := net.Listen("tcp4", a.address)
	if err != nil {
		return OAuthLogin{}, ErrUnavailable
	}
	life, cancel := context.WithTimeout(context.Background(), a.ttl)
	attempt := &codexAttempt{OAuthAttemptStatus{ID: id, State: "waiting"}, cancel, make(chan struct{})}
	a.attempts[id] = attempt
	command := grantActivation{Command: "oauth-" + id, Account: account, ExpectedRevision: old.Revision, AuthGeneration: old.AuthGeneration, CredentialRevision: old.CredentialRevision}
	go a.serve(life, attempt, listener, command, state, verifier)
	sum := sha256.Sum256([]byte(verifier))
	q := url.Values{"client_id": {CodexProfile().ClientID}, "response_type": {"code"}, "redirect_uri": {a.redirect}, "scope": {strings.Join(CodexProfile().Scopes, " ")}, "state": {state}, "code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"}, "originator": {"codex_cli_rs"}, "id_token_add_organizations": {"true"}, "codex_cli_simplified_flow": {"true"}}
	return OAuthLogin{id, CodexProfile().Authorize + "?" + q.Encode()}, nil
}

func (a *CodexAcquisition) Status(id string) OAuthAttemptStatus {
	a.mu.Lock()
	defer a.mu.Unlock()
	if p := a.attempts[id]; p != nil {
		return p.status
	}
	return OAuthAttemptStatus{ID: id, State: "interrupted"}
}

func (a *CodexAcquisition) Cancel(id string) OAuthAttemptStatus {
	a.mu.Lock()
	p := a.attempts[id]
	if p != nil {
		p.cancel()
	}
	a.mu.Unlock()
	if p != nil {
		<-p.done
	}
	return a.Status(id)
}

func (a *CodexAcquisition) Close() {
	a.mu.Lock()
	a.closed = true
	var pending []*codexAttempt
	for _, p := range a.attempts {
		p.cancel()
		pending = append(pending, p)
	}
	a.mu.Unlock()
	for _, p := range pending {
		<-p.done
	}
}

func (a *CodexAcquisition) serve(ctx context.Context, p *codexAttempt, listener net.Listener, command grantActivation, state, verifier string) {
	defer close(p.done)
	defer p.cancel()
	codes := make(chan string, 1)
	var once sync.Once
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		code, ok := codexCallback(r, state, a.redirect)
		if !ok {
			http.Error(w, "Invalid callback", http.StatusBadRequest)
			return
		}
		accepted := false
		once.Do(func() { codes <- code; accepted = true })
		if !accepted {
			http.Error(w, "Callback consumed", http.StatusConflict)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'")
		_, _ = io.WriteString(w, "<script>history.replaceState(null,'',location.pathname)</script>Login received. Return to Theora.")
	})
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 2 * time.Second, ReadTimeout: 3 * time.Second, WriteTimeout: 3 * time.Second, IdleTimeout: time.Second, MaxHeaderBytes: 4096, ErrorLog: log.New(io.Discard, "", 0)}
	served := make(chan struct{})
	go func() { defer close(served); _ = server.Serve(listener) }()
	stateResult := "failed"
	select {
	case code := <-codes:
		a.mu.Lock()
		p.status.State = "verifying"
		a.mu.Unlock()
		grant, err := a.wire.exchange(ctx, code, verifier, a.redirect)
		if err == nil {
			var activated AccountSnapshot
			activated, err = a.store.activateVerifiedGrant(ctx, command, grant)
			if err == nil {
				stateResult = "activated"
				a.mu.Lock()
				p.status.Account = activated.ID
				a.mu.Unlock()
			}
		}
	case <-ctx.Done():
	case <-served:
	}
	shutdown, stopShutdown := context.WithTimeout(context.Background(), 4*time.Second)
	_ = server.Shutdown(shutdown)
	stopShutdown()
	_ = server.Close()
	<-served
	if stateResult != "activated" {
		if ctx.Err() == context.DeadlineExceeded {
			stateResult = "timed_out"
		} else if ctx.Err() != nil {
			stateResult = "cancelled"
		}
	}
	a.mu.Lock()
	p.status.State = stateResult
	a.mu.Unlock()
}

func (a *CodexAcquisition) loginTarget(ctx context.Context, id AccountID, revision uint64) (AccountSnapshot, error) {
	if id == "" && revision == 0 {
		return AccountSnapshot{}, nil
	}
	old, err := a.store.Account(ctx, id)
	if err != nil || old.Spec.Provider != "openai" {
		return AccountSnapshot{}, ErrUnavailable
	}
	if old.Revision != revision {
		return AccountSnapshot{}, ErrConflict
	}
	return old, nil
}

func codexCallback(r *http.Request, state, redirect string) (string, bool) {
	target, _ := url.Parse(redirect)
	if r.Method != http.MethodGet || r.URL.Path != target.Path || r.Host != target.Host {
		return "", false
	}
	if len(r.URL.RawQuery) > 4096 {
		return "", false
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(q["state"]) != 1 || len(q["code"]) != 1 {
		return "", false
	}
	if _, exists := q["error"]; exists {
		return "", false
	}
	if subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(state)) != 1 {
		return "", false
	}
	code := q.Get("code")
	return code, len(code) > 0 && len(code) <= 2048
}
