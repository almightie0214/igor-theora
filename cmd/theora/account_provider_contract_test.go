package main

import (
	"context"
	"errors"
	"github.com/almightie0214/igor-theora/core/claude"
	"github.com/almightie0214/igor-theora/core/codex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newAccountProvider(t *testing.T, name, endpoint string) *fileProvider {
	testHome(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	p := newFileProvider(t.TempDir(), nil)
	p.wake = "invalid-test-address"
	p.latest = func(context.Context, string) (string, error) { return "", errors.New("offline") }
	p.now = func() time.Time { return time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC) }
	for _, n := range []int{2, 1} {
		key := accountKey(name, n)
		path := filepath.Join(p.dir, accountFileName(name, n, ".json"))
		writeProviderLogin(t, path, name, key, p.now().Add(24*time.Hour), p.now())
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
		opts.Decode = func(r io.Reader, _ codex.StreamObserver) (codex.Response, error) {
			data, err := io.ReadAll(r)
			return codex.Response{Items: []codex.Item{{Kind: "text", Text: string(data)}}, Status: "completed"}, err
		}
		file.current = codex.NewClient(file.auth, opts)
	}
	return p
}

func rejectingProvider(t *testing.T) (*fileProvider, *[]string) {
	calls := &[]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/models" {
			_, _ = io.WriteString(w, `{}`)
			return
		}
		*calls = append(*calls, strings.TrimSuffix(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), "-access"))
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, "rejected")
	}))
	t.Cleanup(srv.Close)
	p := newAccountProvider(t, "codex", srv.URL)
	for _, file := range p.files {
		if file.current == nil {
			continue
		}
		opts := codex.CodexOptions(file.auth)
		opts.URL, opts.ModelsURL, opts.QuotaURL = srv.URL+"/model", srv.URL+"/models", ""
		opts.Now = p.now
		file.current = codex.NewClient(file.auth, opts)
	}
	return p, calls
}

func assertRequestRejected(t *testing.T, p *fileProvider) {
	_, err := p.Complete(t.Context(), switchRequest())
	var rejected *codex.ErrProviderRejected
	if !errors.As(err, &rejected) {
		t.Fatal("request did not stop for rejection", err)
	}
}

func writeProviderOrder(t *testing.T, p *fileProvider, body string, stamp time.Time) {
	path := filepath.Join(p.dir, "accounts.json")
	writeTestFile(t, path, body)
	if err := os.Chtimes(path, stamp, stamp); err != nil {
		t.Fatal(err)
	}
}
