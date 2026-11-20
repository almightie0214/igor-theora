package codex

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func serviceFixture(t *testing.T) (json.RawMessage, *rsa.PrivateKey) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]string{"type": "service_account", "project_id": "project-one", "client_email": "one@example.test", "private_key_id": "key-one", "private_key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})), "token_uri": "https://untrusted.invalid/token"})
	if err != nil {
		t.Fatal(err)
	}
	return raw, key
}

func serviceAuth(t *testing.T, raw json.RawMessage) *Auth {
	t.Helper()
	a := &Auth{Provider: "vertex", ServiceAccount: raw, path: filepath.Join(t.TempDir(), "auth.json")}
	if err := saveAuth(a); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadAuth(a.path)
	if err != nil {
		t.Fatal(err)
	}
	return loaded
}

func checkServiceAccountFiles(t *testing.T) {
	raw, _ := serviceFixture(t)
	for _, tc := range []struct {
		name, provider       string
		raw                  json.RawMessage
		key, access, refresh string
		invalid              bool
	}{
		{name: "valid", provider: "vertex", raw: raw},
		{name: "missing", provider: "vertex", invalid: true},
		{name: "mixed key", provider: "vertex", raw: raw, key: "key", invalid: true},
		{name: "mixed access", provider: "vertex", raw: raw, access: "access", invalid: true},
		{name: "mixed refresh", provider: "vertex", raw: raw, refresh: "refresh", invalid: true},
		{name: "wrong type", provider: "vertex", raw: bytes.Replace(raw, []byte(`"service_account"`), []byte(`"other"`), 1), invalid: true},
		{name: "invalid key", provider: "vertex", raw: json.RawMessage(`{"type":"service_account","project_id":"p","client_email":"e","private_key":"not a key"}`), invalid: true},
		{name: "wrong provider", provider: "coral", raw: raw, key: "key", invalid: true},
		{name: "too large", provider: "vertex", raw: json.RawMessage(`{"padding":"` + strings.Repeat("x", 16<<10) + `",` + string(raw[1:])), invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "auth.json")
			a := &Auth{Provider: tc.provider, ServiceAccount: tc.raw, APIKey: tc.key, AccessToken: tc.access, RefreshToken: tc.refresh, path: path}
			body, err := json.Marshal(a)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, body, 0600); err != nil {
				t.Fatal(err)
			}
			loaded, err := LoadAuth(path)
			if tc.invalid {
				if !errors.Is(err, ErrAuthFileInvalid) || loaded != nil {
					t.Fatal("invalid credentials accepted", err)
				}
				return
			}
			if err != nil || !loaded.IsAPIKey() || loaded.DisplayName("vertex") != "one@example.test" {
				t.Fatal("static credential identity lost", err)
			}
			before := loaded.Revision()
			// No path exists here: SetUserAgent must not validate UA, lock or write a file.
			memory := &Auth{Provider: "vertex", ServiceAccount: raw}
			if err := memory.SetUserAgent(t.Context(), "not a CLI UA"); err != nil || memory.Revision() != before {
				t.Fatal("service account entered UA update", err)
			}
		})
	}
}

func TestServiceAccountToken(t *testing.T) {
	raw, key := serviceFixture(t)
	t.Run("JWT cache expiry revision and file", func(t *testing.T) { checkServiceCache(t, raw, key) })
	for _, query := range []bool{false, true} {
		for _, failures := range []int{0, 1, 2} {
			t.Run(fmt.Sprintf("query=%v/401=%d", query, failures), func(t *testing.T) { checkService401(t, raw, query, failures) })
		}
	}
	t.Run("concurrent 401", func(t *testing.T) { checkServiceConcurrent401(t, raw) })
	t.Run("reload snapshot", func(t *testing.T) { checkServiceReload(t, raw) })
	for _, query := range []bool{false, true} {
		for _, after401 := range []bool{false, true} {
			for _, failure := range []string{"400", "429", "503", "disconnect", "body", "invalid", "empty"} {
				t.Run(fmt.Sprintf("query=%v/after401=%v/%s", query, after401, failure), func(t *testing.T) { checkServiceTokenFailure(t, raw, query, after401, failure) })
			}
		}
	}
	t.Run("token redirect", func(t *testing.T) { checkServiceRedirect(t, raw) })
	t.Run("transient exchange retries", func(t *testing.T) { checkServiceExchangeRetry(t, raw) })
}

func verifyServiceAssertion(t *testing.T, r *http.Request, key *rsa.PrivateKey, now time.Time) {
	t.Helper()
	if r.Method != "POST" || r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" || r.ParseForm() != nil || r.Form.Get("grant_type") != "urn:ietf:params:oauth:grant-type:jwt-bearer" {
		t.Error("incorrect token form")
		return
	}
	parts := strings.Split(r.Form.Get("assertion"), ".")
	if len(parts) != 3 {
		t.Error("invalid assertion")
		return
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	hash := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err != nil || rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, hash[:], signature) != nil {
		t.Error("invalid RS256 signature")
	}
	header, _ := base64.RawURLEncoding.DecodeString(parts[0])
	if string(header) != `{"alg":"RS256","typ":"JWT"}` {
		t.Error("incorrect JWT header")
	}
	claims, _ := base64.RawURLEncoding.DecodeString(parts[1])
	var c struct {
		Iss, Scope, Aud string
		Iat, Exp        int64
	}
	if json.Unmarshal(claims, &c) != nil || c.Iss != "one@example.test" || c.Scope != "https://www.googleapis.com/auth/cloud-platform" || c.Aud != "https://oauth2.googleapis.com/token" || c.Iat != now.Unix() || c.Exp-c.Iat != 3600 {
		t.Error("incorrect JWT claims")
	}
}

func serviceOptions(server *httptest.Server) Options {
	opts := VertexOptions()
	opts.URL = server.URL + "/v1/projects/{project}/locations/global/publishers/google/models/{model}:streamGenerateContent?alt=sse"
	opts.ModelsURL, opts.TokenURL, opts.NoRefresh = server.URL+"/models", server.URL+"/token", true
	return opts
}

func serviceOperation(t *testing.T, c *Client, query bool) error {
	t.Helper()
	if query {
		_, err := c.ListedModels(t.Context())
		return err
	}
	result, err := c.Complete(t.Context(), Request{Model: "gemini-test"})
	if err == nil && result.Status != "completed" {
		return fmt.Errorf("incomplete response: %s", result.Status)
	}
	return err
}

func serviceOK(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" {
		fmt.Fprint(w, `{"publisherModels":[]}`)
		return
	}
	fmt.Fprint(w, "event: response.completed\ndata: {\"response\":{}}\n\n")
}

func checkServiceCache(t *testing.T, raw json.RawMessage, key *rsa.PrivateKey) {
	a := serviceAuth(t, raw)
	original, _ := os.ReadFile(a.path)
	revision := a.Revision()
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	var exchanges atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			verifyServiceAssertion(t, r, key, now)
			fmt.Fprintf(w, `{"access_token":"token-%d","expires_in":3600}`, exchanges.Add(1))
			return
		}
		if r.Header.Get("Authorization") != fmt.Sprintf("Bearer token-%d", exchanges.Load()) {
			t.Error("missing derived bearer")
		}
		if r.Method == "POST" && r.URL.RequestURI() != "/v1/projects/project-one/locations/global/publishers/google/models/gemini-test:streamGenerateContent?alt=sse" {
			t.Error("incorrect model URL", r.URL)
		}
		serviceOK(w, r)
	}))
	defer server.Close()
	opts := serviceOptions(server)
	opts.Now = func() time.Time { return now }
	c := NewClient(a, opts)
	for _, query := range []bool{false, true} {
		if err := serviceOperation(t, c, query); err != nil {
			t.Fatal(err)
		}
	}
	if exchanges.Load() != 1 {
		t.Fatal("cache not shared across operations")
	}
	now = now.Add(3540 * time.Second)
	if err := serviceOperation(t, c, false); err != nil || exchanges.Load() != 2 {
		t.Fatal("expiry margin", err)
	}
	second, err := LoadAuth(a.path)
	if err != nil {
		t.Fatal(err)
	}
	if err := serviceOperation(t, NewClient(second, opts), true); err != nil || exchanges.Load() != 3 {
		t.Fatal("independent owner", err)
	}
	after, _ := os.ReadFile(a.path)
	if !bytes.Equal(original, after) || a.Revision() != revision || second.Revision() != revision {
		t.Fatal("derived tokens altered durable credentials")
	}
	if entries, _ := os.ReadDir(filepath.Dir(a.path)); len(entries) != 1 {
		t.Fatal("unexpected credential artifacts")
	}
}

func checkService401(t *testing.T, raw json.RawMessage, query bool, failures int) {
	a := serviceAuth(t, raw)
	tokens, models := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			tokens++
			fmt.Fprintf(w, `{"access_token":"token-%d","expires_in":3600}`, tokens)
			return
		}
		models++
		if r.Header.Get("Authorization") != fmt.Sprintf("Bearer token-%d", tokens) {
			t.Error("wrong retry bearer")
		}
		if models <= failures {
			w.WriteHeader(401)
			return
		}
		serviceOK(w, r)
	}))
	defer server.Close()
	err := serviceOperation(t, NewClient(a, serviceOptions(server)), query)
	if failures == 2 {
		assertJudgeAuthRevision(t, err, a.Revision())
	} else if err != nil {
		t.Fatal(err)
	}
	want := 1
	if failures > 0 {
		want = 2
	}
	if models != want || tokens != want {
		t.Fatal("not exactly one 401 exchange", models, tokens)
	}
}

func checkServiceConcurrent401(t *testing.T, raw json.RawMessage) {
	a := serviceAuth(t, raw)
	var tokens atomic.Int32
	arrivals, release := make(chan struct{}, 2), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			fmt.Fprintf(w, `{"access_token":"token-%d","expires_in":3600}`, tokens.Add(1))
			return
		}
		if r.Header.Get("Authorization") == "Bearer token-1" {
			arrivals <- struct{}{}
			<-release
			w.WriteHeader(401)
			return
		}
		serviceOK(w, r)
	}))
	defer server.Close()
	defer unblock()
	c := NewClient(a, serviceOptions(server))
	ctx, cancel := authTestContext(t)
	defer cancel()
	done := make(chan error, 2)
	for range 2 {
		go func() { _, err := c.Complete(ctx, Request{}); done <- err }()
	}
	for range 2 {
		awaitSignal(t, ctx, arrivals, "concurrent initial token")
	}
	unblock()
	for range 2 {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	if tokens.Load() != 2 {
		t.Fatal("duplicate concurrent reissue", tokens.Load())
	}
}

func checkServiceReload(t *testing.T, raw json.RawMessage) {
	a := serviceAuth(t, raw)
	revision := a.Revision()
	arrived, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	var tokens atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			n := tokens.Add(1)
			_ = r.ParseForm()
			parts := strings.Split(r.Form.Get("assertion"), ".")
			claims, _ := base64.RawURLEncoding.DecodeString(parts[1])
			email := "one@example.test"
			if n > 1 {
				email = "two@example.test"
			}
			if !strings.Contains(string(claims), email) {
				t.Error("token not from sent snapshot")
			}
			if n == 1 {
				close(arrived)
				<-release
			}
			fmt.Fprintf(w, `{"access_token":"token-%d","expires_in":3600}`, n)
			return
		}
		project, bearer := "project-one", "token-1"
		status := 403
		if tokens.Load() > 1 {
			project, bearer, status = "project-two", "token-2", 200
		}
		if !strings.Contains(r.URL.Path, "/projects/"+project+"/") || r.Header.Get("Authorization") != "Bearer "+bearer {
			t.Error("mixed credential snapshots")
		}
		if status != 200 {
			w.WriteHeader(status)
			fmt.Fprint(w, `{"message":"old snapshot rejected"}`)
			return
		}
		serviceOK(w, r)
	}))
	defer server.Close()
	defer unblock()
	c := NewClient(a, serviceOptions(server))
	ctx, cancel := authTestContext(t)
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := c.Complete(ctx, Request{Model: "gemini-test"}); done <- err }()
	awaitSignal(t, ctx, arrived, "delayed token response")
	next := bytes.ReplaceAll(bytes.ReplaceAll(raw, []byte("project-one"), []byte("project-two")), []byte("one@example.test"), []byte("two@example.test"))
	replacement := &Auth{Provider: "vertex", ServiceAccount: next, path: a.path}
	if err := saveAuth(replacement); err != nil {
		t.Fatal(err)
	}
	if err := a.Reload(); err != nil {
		t.Fatal(err)
	}
	unblock()
	select {
	case err := <-done:
		var rejected *ErrProviderRejected
		if !errors.As(err, &rejected) || rejected.AuthRevision != revision || rejected.Status != 403 {
			t.Fatal("late rejection lost original revision", err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if a.Revision() == revision {
		t.Fatal("reload did not change credential revision")
	}
	if err := serviceOperation(t, c, false); err != nil || tokens.Load() != 2 {
		t.Fatal("next request did not adopt replacement", err)
	}
}

func checkServiceTokenFailure(t *testing.T, raw json.RawMessage, query, after401 bool, failure string) {
	a := serviceAuth(t, raw)
	var recovered atomic.Bool
	var tokens, waits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/token" {
			if after401 && r.Header.Get("Authorization") == "Bearer stale" {
				w.WriteHeader(401)
				return
			}
			serviceOK(w, r)
			return
		}
		n := tokens.Add(1)
		if after401 && n == 1 {
			fmt.Fprint(w, `{"access_token":"stale","expires_in":3600}`)
			return
		}
		if recovered.Load() {
			fmt.Fprint(w, `{"access_token":"recovered","expires_in":3600}`)
			return
		}
		serviceTokenFailure(w, r, failure)
	}))
	defer server.Close()
	opts := serviceOptions(server)
	opts.Wait = func(context.Context, time.Duration) error { waits.Add(1); return ErrProviderUnavailable }
	c := NewClient(a, opts)
	err := serviceOperation(t, c, query)
	var rejected *ErrProviderRejected
	refused := failure == "400" || failure == "invalid" || failure == "empty"
	if err == nil || errors.As(err, &rejected) != refused {
		t.Fatal("wrong exchange policy", err)
	}
	if refused && (rejected.AuthRevision != a.Revision() || waits.Load() != 0) {
		t.Fatal("refusal retried or revision lost", err)
	}
	sa, _ := parseServiceAccount(raw)
	for _, secret := range []string{sa.PrivateKey, "assertion", "response-secret"} {
		if strings.Contains(err.Error(), secret) {
			t.Fatal("unsafe token error")
		}
	}
	recovered.Store(true)
	if err := serviceOperation(t, c, query); err != nil {
		t.Fatal("same credentials could not recover", err)
	}
}

func serviceTokenFailure(w http.ResponseWriter, r *http.Request, failure string) {
	switch failure {
	case "400":
		w.WriteHeader(400)
		fmt.Fprint(w, `{"error":"invalid_grant","error_description":"assertion response-secret"}`)
	case "429":
		w.WriteHeader(429)
	case "503":
		w.WriteHeader(503)
	case "invalid":
		fmt.Fprint(w, `{"access_token":"response-secret",`)
	case "empty":
		fmt.Fprint(w, `{}`)
	default:
		conn, buffer, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		if failure == "body" {
			fmt.Fprint(buffer, "HTTP/1.1 200 OK\r\nContent-Length: 500\r\n\r\n{\"access_token\":\"response-secret\"")
			_ = buffer.Flush()
		}
	}
}

func checkServiceExchangeRetry(t *testing.T, raw json.RawMessage) {
	for _, after401 := range []bool{false, true} {
		t.Run(fmt.Sprint(after401), func(t *testing.T) {
			auth := serviceAuth(t, raw)
			var tokens, waits atomic.Int32
			var recover atomic.Bool
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/token" {
					n := tokens.Add(1)
					if after401 && n == 1 {
						fmt.Fprint(w, `{"access_token":"stale","expires_in":3600}`)
						return
					}
					if !recover.Load() {
						w.WriteHeader(503)
						return
					}
					fmt.Fprint(w, `{"access_token":"fresh","expires_in":3600}`)
					return
				}
				if r.Header.Get("Authorization") == "Bearer stale" {
					w.WriteHeader(401)
					return
				}
				serviceOK(w, r)
			}))
			defer server.Close()
			opts := serviceOptions(server)
			opts.Wait = func(context.Context, time.Duration) error { waits.Add(1); recover.Store(true); return nil }
			if err := serviceOperation(t, NewClient(auth, opts), false); err != nil || waits.Load() != 1 {
				t.Fatal("transient exchange did not use transport retry", err)
			}
		})
	}
}

func checkServiceRedirect(t *testing.T, raw json.RawMessage) {
	var forwarded atomic.Int32
	destination := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { forwarded.Add(1) }))
	defer destination.Close()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, destination.URL, 307) }))
	defer origin.Close()
	a := serviceAuth(t, raw)
	c := NewClient(a, serviceOptions(origin))
	c.http.CheckRedirect = func(*http.Request, []*http.Request) error { t.Error("parent redirect policy used"); return nil }
	err := serviceOperation(t, c, true)
	var rejected *ErrProviderRejected
	if !errors.As(err, &rejected) || rejected.Status != 307 || forwarded.Load() != 0 {
		t.Fatal("assertion redirect", err)
	}
}

func checkVertexModelPages(t *testing.T) {
	for _, mode := range []string{"pages", "invalid", "large", "endless"} {
		t.Run(mode, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.URL.Query().Get("view") != "PUBLISHER_MODEL_VIEW_BASIC" || r.URL.Query().Get("pageSize") != "100" {
					t.Error("model list options lost")
				}
				switch mode {
				case "invalid":
					fmt.Fprint(w, `{"publisherModels":`)
				case "large":
					fmt.Fprint(w, strings.Repeat(" ", (1<<20)+1))
				case "endless":
					fmt.Fprint(w, `{"publisherModels":[],"nextPageToken":"again"}`)
				default:
					if calls == 1 {
						fmt.Fprint(w, `{"publisherModels":[{"name":"publishers/google/models/gemini-one"},{"name":"publishers/google/models/imagen"}],"nextPageToken":"next +/&"}`)
						return
					}
					if r.URL.Query().Get("pageToken") != "next +/&" {
						t.Error("page token changed")
					}
					fmt.Fprint(w, `{"publisherModels":[{"name":"publishers/google/models/gemini-two","context_length":999}]}`)
				}
			}))
			defer server.Close()
			opts := VertexOptions()
			opts.ModelsURL = server.URL + "?view=PUBLISHER_MODEL_VIEW_BASIC&pageSize=100"
			models, err := NewClient(testAuth(), opts).ListedModels(t.Context())
			if mode == "pages" {
				if err != nil || calls != 2 || !reflect.DeepEqual(models, map[string]CatalogModel{"gemini-one": {}, "gemini-two": {}}) {
					t.Fatal(models, calls, err)
				}
			} else if models != nil || err == nil {
				t.Fatal("partial or invalid catalog accepted", models, err)
			}
			if mode == "endless" && calls != 20 {
				t.Fatal("page bound", calls)
			}
		})
	}
}
