package codex

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func authJWT(account string) string {
	return "header." + base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"https://api.openai.com/auth":{"chatgpt_account_id":%q}}`, account))) + ".signature"
}

func TestAccountIDFromJWT(t *testing.T) {
	got, err := AccountIDFromJWT(authJWT("account-1"))
	if err != nil || got != "account-1" {
		t.Fatalf("got %q, %v", got, err)
	}
	for _, token := range []string{"", "broken", "a.!.b", "a." + base64.RawURLEncoding.EncodeToString([]byte(`{}`)) + ".b", authJWT("")} {
		if _, err := AccountIDFromJWT(token); err == nil {
			t.Fatalf("accepted invalid JWT %q", token)
		}
	}
}

func TestLoadAuthRejectsCorruptFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "auth.json")
	if _, err := LoadAuth(path); !errors.Is(err, ErrNotLoggedIn) {
		t.Fatalf("missing: %v", err)
	}
	for _, body := range []string{`{`, `{}`, `{"access_token":"secret"} trailing`} {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadAuth(path); !errors.Is(err, ErrAuthFileInvalid) {
			t.Fatalf("corrupt: %v", err)
		}
	}
}

func TestRefreshRewritesFileAtomically(t *testing.T) {
	for _, fail := range []bool{true, false} {
		t.Run(fmt.Sprint(fail), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "auth.json")
			original := `{"access_token":"old-access","refresh_token":"old-refresh","id_token":"old-id","account_id":"account-1","email":"account@example.test","expires_at":"2020-01-01T00:00:00Z"}`
			if err := os.WriteFile(path, []byte(original), 0600); err != nil {
				t.Fatal(err)
			}
			auth, err := LoadAuth(path)
			if err != nil {
				t.Fatal(err)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" {
					t.Errorf("bad refresh request")
				}
				var request map[string]string
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Error(err)
				}
				if len(request) != 3 || request["grant_type"] != "refresh_token" || request["client_id"] != oauthClientID || request["refresh_token"] != "old-refresh" {
					t.Error("incorrect refresh token body")
				}
				if fail {
					w.WriteHeader(401)
					fmt.Fprint(w, `{"refresh_token":"old-refresh"}`)
					return
				}
				fmt.Fprintf(w, `{"access_token":"new-access","refresh_token":"new-refresh","id_token":%q,"expires_in":3600}`, authJWT("account-1"))
			}))
			defer server.Close()
			client := NewClient(auth, Options{TokenURL: server.URL})
			err = auth.Refresh(context.Background(), client)
			body, readErr := os.ReadFile(path)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if fail {
				var rejected *ErrProviderRejected
				if !errors.As(err, &rejected) {
					t.Fatalf("want rejection, got %v", err)
				}
				if string(body) != original || auth.AccessToken != "old-access" {
					t.Fatal("failed refresh changed credentials")
				}
				if strings.Contains(err.Error(), "old-refresh") {
					t.Fatal("refresh token leaked")
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				saved, err := LoadAuth(path)
				if err != nil {
					t.Fatal(err)
				}
				if saved.AccessToken != "new-access" || saved.RefreshToken != "new-refresh" || saved.Email != "account@example.test" || saved.ExpiresAt.Before(time.Now()) {
					t.Fatal("credentials not replaced")
				}
			}
			assertAuthFiles(t, path)
		})
	}
}

func assertAuthFiles(t *testing.T, path string) {
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatal("temporary file left behind")
	}
	stat, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := stat.Mode().Perm(); perm&0077 != 0 && perm != 0666 {
		t.Fatalf("permissions %o", perm)
	}
}

func TestRefreshPersistenceFailureKeepsMemoryAndRemovesTemporaryFile(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "occupied")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"access_token":"new-access","refresh_token":"new-refresh","expires_in":3600}`)
	}))
	defer server.Close()
	auth := &Auth{AccessToken: "old-access", RefreshToken: "old-refresh", AccountID: "account", path: path}
	err := auth.Refresh(context.Background(), NewClient(auth, Options{TokenURL: server.URL}))
	var rejected *ErrProviderRejected
	if !errors.As(err, &rejected) {
		t.Fatalf("got %v", err)
	}
	if auth.AccessToken != "old-access" || auth.RefreshToken != "old-refresh" {
		t.Fatal("failed persistence changed memory")
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || !entries[0].IsDir() {
		t.Fatal("failed persistence left temporary file")
	}
}

func TestRefreshCancellationDuringTokenBody(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer server.Close()
	auth := testAuth()
	client := NewClient(auth, Options{TokenURL: server.URL})
	client.http.Transport = cancelBodyTransport{client.http.Transport, cancel}
	err := auth.Refresh(ctx, client)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
}

type cancelBodyTransport struct {
	base   http.RoundTripper
	cancel context.CancelFunc
}

func (c cancelBodyTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	response, err := c.base.RoundTrip(req)
	if err == nil {
		response.Body = cancelBodyReader{response.Body, c.cancel}
	}
	return response, err
}

type cancelBodyReader struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (r cancelBodyReader) Read(p []byte) (int, error) {
	r.cancel()
	return r.ReadCloser.Read(p)
}

func TestCancelledRequestDoesNotWaitForAnotherRefresh(t *testing.T) {
	first, stopFirst := context.WithCancel(context.Background())
	defer stopFirst()
	started := make(chan struct{})
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		close(started)
		<-release
	}))
	defer server.Close()
	defer close(release)
	auth := testAuth()
	auth.ExpiresAt = time.Now().Add(-time.Minute)
	client := NewClient(auth, Options{TokenURL: server.URL})
	refreshDone := make(chan error, 1)
	go func() { refreshDone <- auth.Refresh(first, client) }()
	<-started
	second, stopSecond := context.WithCancel(context.Background())
	stopSecond()
	requestDone := make(chan error, 1)
	go func() { _, err := client.Complete(second, Request{}); requestDone <- err }()
	select {
	case err := <-requestDone:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("got %v", err)
		}
	case <-time.After(time.Second):
		t.Error("cancelled request waited for another request's refresh")
	}
	stopFirst()
	<-refreshDone
}
