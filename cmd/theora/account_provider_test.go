package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/claude"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
)

func newAccountProvider(t *testing.T, name, endpoint string) *fileProvider {
	p := newFileProvider(t.TempDir(), nil)
	p.latest = func(context.Context, string) (string, error) { return "", errors.New("offline") }
	p.now = func() time.Time { return time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC) }
	for _, n := range []int{2, 1} {
		key := accountKey(name, n)
		path := filepath.Join(p.dir, accountFileName(name, n, ".json"))
		writeProviderLogin(t, path, name, key, p.now().Add(time.Hour), p.now())
		if _, err := p.client(context.Background(), name); err != nil {
			t.Fatal(err)
		}
		file := p.files[key]
		opts := codex.CodexOptions(file.auth)
		if name == "xai" {
			opts = codex.XAIOptions()
		}
		if name == "claude" {
			opts = claude.Options(file.auth)
		}
		opts.URL, opts.QuotaURL, opts.TokenURL = endpoint+"/model", endpoint+"/quota", endpoint+"/token"
		opts.Now = p.now
		opts.Decode = func(r io.Reader) (codex.Response, error) {
			data, err := io.ReadAll(r)
			return codex.Response{Items: []codex.Item{{Kind: "text", Text: string(data)}}, Status: "completed"}, err
		}
		file.current = codex.NewClient(file.auth, opts)
	}
	return p
}

func writeProviderOrder(t *testing.T, p *fileProvider, body string, stamp time.Time) {
	path := filepath.Join(p.dir, "accounts.json")
	writeTestFile(t, path, body)
	if err := os.Chtimes(path, stamp, stamp); err != nil {
		t.Fatal(err)
	}
}

func TestFileProviderFollowsOrderFile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, r.Header.Get("Authorization"))
	}))
	defer srv.Close()
	p := newAccountProvider(t, "codex", srv.URL)
	var logs bytes.Buffer
	p.logger = slog.New(slog.NewJSONHandler(&logs, nil))
	stamp := p.now()
	for _, step := range []struct {
		name, order, remove, want string
		add, sameStamp            bool
	}{
		{name: "no order", want: "codex"},
		{name: "new priority", order: `{"codex":["codex-2","codex"]}`, want: "codex-2"},
		{name: "unchanged mtime", order: `{"codex":["codex","codex-2"]}`, sameStamp: true, want: "codex-2"},
		{name: "missing listed file", order: `{"codex":["codex-99","codex-2"]}`, want: "codex-2"},
		{name: "omitted file appended", order: `{"codex":["codex-99"]}`, want: "codex"},
		{name: "deleted file skipped", order: `{"codex":["codex-2","codex"]}`, remove: "codex-auth-2.json", want: "codex"},
		{name: "added file seen without order change", add: true, sameStamp: true, want: "codex-2"},
		{name: "invalid JSON", order: `{"codex":`, want: "codex"},
		{name: "invalid document", order: `{"codex":["codex-2","codex-2"]}`, want: "codex"},
		{name: "provider absent", order: `{"xai":["xai"]}`, want: "codex"},
		{name: "order removed", remove: "accounts.json", want: "codex"},
	} {
		t.Run(step.name, func(t *testing.T) {
			if !step.sameStamp {
				stamp = stamp.Add(time.Hour)
			}
			if step.order != "" {
				writeProviderOrder(t, p, step.order, stamp)
			}
			if step.remove != "" {
				if err := os.Remove(filepath.Join(p.dir, step.remove)); err != nil {
					t.Fatal(err)
				}
			}
			if step.add {
				writeProviderLogin(t, p.files["codex-2"].path, "codex", "codex-2", p.now().Add(time.Hour), stamp)
			}
			result, err := p.Complete(context.Background(), codex.Request{})
			if err != nil || result.Items[0].Text != "Bearer "+step.want+"-access" {
				t.Fatalf("selected %v, %v; want %s", result, err, step.want)
			}
		})
	}
	if strings.Count(logs.String(), "invalid account order") != 2 {
		t.Fatal("invalid documents must warn once each", logs.String())
	}
}

func TestFileProviderAccountObjects(t *testing.T) {
	for _, name := range []string{"codex", "claude"} {
		t.Run(name, func(t *testing.T) { checkAccountObjects(t, name) })
	}
}

func checkAccountObjects(t *testing.T, name string) {
	var p *fileProvider
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !p.mu.TryLock() {
			t.Error("request I/O held the provider mutex")
		} else {
			p.mu.Unlock()
		}
		if r.URL.Path == "/quota" {
			if r.Header.Get("Authorization") != "Bearer changed-access" {
				t.Error("quota did not share the reloaded auth")
			}
			assertAccountHeaders(t, name, "|"+r.Header.Get("ChatGPT-Account-ID")+"|"+r.Header.Get("User-Agent"))
			fmt.Fprint(w, `{"plan_type":"shared","rate_limit":{},"limits":[]}`)
			return
		}
		fmt.Fprintf(w, "%s|%s|%s", r.Header.Get("Authorization"), r.Header.Get("ChatGPT-Account-ID"), r.Header.Get("User-Agent"))
	}))
	defer srv.Close()
	p = newAccountProvider(t, name, srv.URL)
	first, second := p.files[name], p.files[name+"-2"]
	if first.auth == second.auth || first.current == second.current {
		t.Fatal("accounts share objects")
	}
	auth, client := second.auth, second.current
	writeProviderOrder(t, p, fmt.Sprintf(`{"%s":["%s-2","%s"]}`, name, name, name), p.now())
	writeProviderLogin(t, second.path, name, "changed", p.now().Add(time.Hour), p.now().Add(time.Hour))
	result, err := p.Complete(context.Background(), codex.Request{Provider: name})
	if err != nil || !strings.HasPrefix(result.Items[0].Text, "Bearer changed-access|") {
		t.Fatal("model did not reload", result, err)
	}
	assertAccountHeaders(t, name, result.Items[0].Text)
	if _, err := p.quota(context.Background(), name); err != nil {
		t.Fatal("quota failed", err)
	}
	if second.auth != auth || second.current != client || first.auth.AccessToken != name+"-access" {
		t.Fatal("reload replaced objects or changed another account")
	}
	if err := os.Remove(second.path); err != nil {
		t.Fatal(err)
	}
	result, err = p.Complete(context.Background(), codex.Request{Provider: name})
	if err != nil || !strings.HasPrefix(result.Items[0].Text, "Bearer "+name+"-access|") {
		t.Fatal("deleted priority account still used", result, err)
	}
}

func assertAccountHeaders(t *testing.T, name, text string) {
	if name == "codex" && !strings.Contains(text, "|changed-account|") {
		t.Error("stale account header", text)
	}
	if name == "claude" && !strings.HasSuffix(text, "|claude-cli/changed") {
		t.Error("stale UA header", text)
	}
}

func TestFileProviderAccountErrors(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("Authorization") != "Bearer codex-2-access" {
			t.Error("request switched accounts on error")
		}
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer srv.Close()
	p := newAccountProvider(t, "codex", srv.URL)
	stamp := p.now()
	writeProviderOrder(t, p, `{"codex":["codex-2","codex"]}`, stamp)
	file := p.files["codex-2"]
	for _, data := range []string{`{"access_token":`, `{"provider":"xai","access_token":"a","refresh_token":"r","expires_at":"2099-01-01T00:00:00Z"}`} {
		stamp = stamp.Add(time.Hour)
		writeTestFile(t, file.path, data)
		if err := os.Chtimes(file.path, stamp, stamp); err != nil {
			t.Fatal(err)
		}
		_, err := p.Complete(context.Background(), codex.Request{})
		assertProviderBody(t, err, "invalid codex authentication; run theora login --provider codex")
	}
	if calls != 0 {
		t.Fatal("invalid first file fell through to another account", calls)
	}
	writeProviderLogin(t, file.path, "codex", "codex-2", p.now().Add(time.Hour), stamp.Add(time.Hour))
	for i := 0; i < 2; i++ {
		_, err := p.Complete(context.Background(), codex.Request{})
		var rejected *codex.ErrProviderRejected
		if !errors.As(err, &rejected) || rejected.Status != http.StatusBadRequest {
			t.Fatal("request error type changed", err)
		}
	}
	if calls != 2 {
		t.Fatal("error triggered extra attempts", calls)
	}
	if err := os.Remove(file.path); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(p.files["codex"].path); err != nil {
		t.Fatal(err)
	}
	_, err := p.Complete(context.Background(), codex.Request{})
	assertProviderBody(t, err, "not logged in to codex; run theora login --provider codex")
}

func TestRunWithNumberedAccountOnly(t *testing.T) {
	dir := gitProject(t)
	cfg, err := config.Load(filepath.Join(dir, ".theora", "config", "theora.json"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Roles.Implementer.Provider, cfg.Roles.Reviewer.Provider, cfg.Roles.Maestro.Provider, cfg.Roles.Briefer.Provider = "xai", "xai", "xai", "xai"
	writeProviderLogin(t, filepath.Join(dir, ".theora", "config", "xai-auth-2.json"), "xai", "numbered", time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC))
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if err := runEngine(ctx, cfg, nil, "127.0.0.1:0"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("numbered-only run: %v", err)
	}
}
