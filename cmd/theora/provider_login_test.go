package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestFileProviderUpdatesUserAgentDaily(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	p := newFileProvider(t.TempDir(), slog.New(slog.NewJSONHandler(&logs, nil)))
	file := p.files["claude"]
	writeTestFile(t, file.path, `{"provider":"claude","access_token":"access","refresh_token":"refresh","user_agent":"claude-cli/2.1.292 (external, cli)","expires_at":"2099-01-01T00:00:00Z"}`)
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	p.now = func() time.Time { return now }
	version, calls := "2.2.0", 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if version == "fail" {
			w.WriteHeader(503)
			return
		}
		fmt.Fprintf(w, `{"tag_name":"v%s"}`, version)
	}))
	defer srv.Close()
	p.latest = func(ctx context.Context, name string) (string, error) {
		if !p.mu.TryLock() {
			t.Error("UA network request held provider mutex")
		} else {
			p.mu.Unlock()
		}
		return codex.LatestCLIVersion(ctx, name, srv.URL)
	}
	first, err := p.client(context.Background(), "claude")
	if err != nil || calls != 1 {
		t.Fatal("first check", calls, err)
	}
	auth := file.auth
	assertFileUserAgent(t, file.path, "2.2.0")
	for _, step := range []struct {
		after         time.Duration
		version, want string
		calls         int
	}{
		{23 * time.Hour, "2.3.0", "2.2.0", 1},
		{time.Hour, "2.1.299", "2.2.0", 2},
		{24 * time.Hour, "2.3.0", "2.3.0", 3},
		{24 * time.Hour, "fail", "2.3.0", 4},
		{time.Hour, "2.4.0", "2.3.0", 4},
	} {
		now = now.Add(step.after)
		version = step.version
		client, err := p.client(context.Background(), "claude")
		if err != nil || client != first || file.auth != auth || calls != step.calls {
			t.Fatal("daily check", calls, err)
		}
		assertFileUserAgent(t, file.path, step.want)
	}
	if !strings.Contains(logs.String(), `"level":"INFO"`) || strings.Contains(logs.String(), "refresh") {
		t.Fatal("missing or unsafe INFO", logs.String())
	}
}

func assertFileUserAgent(t *testing.T, path, version string) {
	auth, err := codex.LoadAuth(path)
	if err != nil {
		t.Fatal(err)
	}
	if auth.UserAgent != codex.CLIUserAgent("claude", version) {
		t.Fatal("wrong saved UA", auth.UserAgent)
	}
}

func TestConsoleProviderConnectXAIReturnsCode(t *testing.T) {
	t.Parallel()
	dir, _, c, h := writeConsole(t)
	changed, bits, unsubscribe := c.signals.subscribe()
	defer unsubscribe()
	started, done := make(chan struct{}), make(chan error, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"device_code":"secret-device","user_code":"ABCD","verification_uri_complete":"https://example.invalid/device?user_code=ABCD","expires_in":600}`)
	}))
	defer srv.Close()
	ctx, cancel := context.WithCancel(c.ctx)
	defer cancel()
	c.loginRun = func(_ context.Context, name, project string, out io.Writer) error {
		if name != "xai" || project != dir {
			t.Error("wrong login arguments")
		}
		opts := codex.DeviceOptions{DeviceURL: srv.URL, TokenURL: srv.URL, Wait: func(ctx context.Context, d time.Duration) error {
			close(started)
			<-ctx.Done()
			return ctx.Err()
		}}
		err := loginProvider(ctx, name, authPath(project, name), out, codex.LoginOptions{}, opts)
		done <- err
		return err
	}
	response := consolePost(h, "/provider/connect", `{"provider":"xai"}`)
	if response.Code != 200 {
		t.Fatal(response.Code, response.Body)
	}
	var result map[string]string
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result) != 2 || result["url"] != "https://example.invalid/device?user_code=ABCD" || result["code"] != "ABCD" {
		t.Fatal(result)
	}
	awaitSignal(t, started)
	if response := consolePost(h, "/provider/connect", `{"provider":"claude"}`); response.Code != 409 {
		t.Fatal(response.Code)
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	awaitSignal(t, changed)
	if bits()&1 == 0 {
		t.Fatal("login completion did not publish changed")
	}
}

type providerLoginOutput chan string

func (out providerLoginOutput) Write(data []byte) (int, error) {
	out <- string(data)
	return len(data), nil
}

func TestClaudeLoginCommandPrintsURL(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			fmt.Fprint(w, `{"access_token":"secret-access","refresh_token":"secret-refresh","expires_in":28800}`)
			return
		}
		fmt.Fprint(w, `{"tag_name":"v2.1.292"}`)
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "claude-auth.json")
	out, done := make(providerLoginOutput, 1), make(chan error, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	go func() {
		done <- loginProvider(ctx, "claude", path, out, codex.LoginOptions{AuthorizeURL: srv.URL, TokenURL: srv.URL, ReleaseBaseURL: srv.URL}, codex.DeviceOptions{})
	}()
	var printed string
	select {
	case printed = <-out:
	case err := <-done:
		t.Fatal(err)
	}
	parsed, err := url.Parse(strings.TrimSpace(printed))
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Query().Get("code") != "true" || strings.Count(printed, "\n") != 1 {
		t.Fatal("wrong Claude output", printed)
	}
	browser := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := browser.Get(parsed.Query().Get("redirect_uri") + "?" + url.Values{"state": {parsed.Query().Get("state")}, "code": {"approved"}}.Encode())
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != 302 {
		t.Fatal(response.StatusCode)
	}
	if strings.Contains(printed, "secret-") {
		t.Fatal("token in stdout")
	}
}

func TestConsoleProviderConnectClaudeAndFailure(t *testing.T) {
	t.Parallel()
	for _, failure := range []bool{false, true} {
		t.Run(fmt.Sprint(failure), func(t *testing.T) {
			_, _, c, h := writeConsole(t)
			release := make(chan struct{})
			defer close(release)
			c.loginRun = func(ctx context.Context, name, project string, out io.Writer) error {
				if name != "claude" {
					t.Error(name)
				}
				if failure {
					return errors.New("login failed")
				}
				_, err := fmt.Fprint(out, "https://example.invalid/authorize\n")
				<-release
				return err
			}
			response := consolePost(h, "/provider/connect", `{"provider":"claude"}`)
			if failure {
				if response.Code != 500 {
					t.Fatal(response.Code)
				}
				c.mu.Lock()
				last := c.loginError
				c.mu.Unlock()
				if last == nil || last.Provider != "claude" || last.Message != "login failed" || last.At.IsZero() {
					t.Fatal(last)
				}
				return
			}
			if response.Code != 200 || !strings.Contains(response.Body.String(), `"url":"https://example.invalid/authorize"`) {
				t.Fatal(response.Code, response.Body)
			}
			if response := consolePost(h, "/provider/connect", `{"provider":"xai"}`); response.Code != 409 {
				t.Fatal(response.Code)
			}
		})
	}
}
