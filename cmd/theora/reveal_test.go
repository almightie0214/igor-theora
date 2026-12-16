package main_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestRevealConversationFile(t *testing.T) {
	t.Parallel()
	home, profile := configuredHome(t)
	repo, bin := projectRepo(t), testdir.New(t)
	const file = "docs/first draft.txt"
	testdir.Write(t, filepath.Join(repo, file), "draft")
	program := "xdg-open"
	if runtime.GOOS == "windows" {
		program = "explorer.exe"
	}
	if err := copyExecutable(os.Args[0], filepath.Join(bin, program)); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	selected, reveal := fileManager(t, done)
	defer close(done)
	searchPath := "PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH")
	model := testdir.ModelServer(t, func(*http.Request, codex.Request) (codex.Response, error) { return testdir.Text("Ready."), nil })
	c := startConsole(t, home, profile, model, searchPath, reveal)
	path := c.createConversationWithMode(repo, "Hello", "full")
	var view struct {
		Repo      string
		CanReveal bool `json:"can_reveal"`
	}
	c.get(path, &view)
	full := filepath.Join(view.Repo, file)
	if !view.CanReveal {
		t.Fatal("local view should allow reveal")
	}
	checkCopiedPath(t, c, path, file, view.Repo)
	checkRemoteReveal(t, c, path)
	c.call("POST", path+"/reveal", map[string]string{"path": "missing.txt"}, 404)
	c.call("POST", path+"/reveal", map[string]string{"path": "docs"}, 400)
	// Keep the file manager open through the next exclusive conversation read.
	c.client.Timeout = 10 * time.Second
	c.call("POST", path+"/reveal", map[string]string{"path": file}, 200)
	want := filepath.Dir(full)
	if runtime.GOOS == "windows" {
		want = "/select," + full
	}
	if got := receive(t, selected, nil, "file manager"); got != want {
		t.Fatalf("file manager received %q, want %q", got, want)
	}
	c.get(path, &view)
}

func checkCopiedPath(t *testing.T, c *testConsole, endpoint, file, repo string) {
	t.Helper()
	var copied struct{ Path string }
	c.get(endpoint+"/file-path?path="+url.QueryEscape(file), &copied)
	if want := filepath.Join(repo, file); !strings.EqualFold(copied.Path, want) {
		t.Fatalf("copied path %q, want %q", copied.Path, want)
	}
}

func fileManager(t *testing.T, done <-chan struct{}) (<-chan string, string) {
	t.Helper()
	selected := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		args, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		select {
		case selected <- string(args):
		case <-done:
		}
		<-done
	}))
	t.Cleanup(server.Close)
	return selected, "THEORA_TEST_REVEAL=" + server.URL
}

func checkRemoteReveal(t *testing.T, c *testConsole, path string) {
	t.Helper()
	remote := func(method, url string, body io.Reader, want int) *http.Response {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, c.base+url, body)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = "console.test.ts.net"
		req.Header.Set("Origin", "https://"+req.Host)
		req.Header.Set("Content-Type", "application/json")
		for _, cookie := range c.client.Jar.Cookies(req.URL) {
			req.AddCookie(cookie)
		}
		resp, err := c.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { resp.Body.Close() })
		if resp.StatusCode != want {
			t.Fatalf("remote %s %s: %s", method, url, responseDetail(resp))
		}
		return resp
	}
	var view struct {
		CanReveal *bool `json:"can_reveal"`
	}
	resp := remote("GET", path, nil, 200)
	if err := json.NewDecoder(resp.Body).Decode(&view); err != nil || view.CanReveal == nil || *view.CanReveal {
		t.Fatalf("remote view should disable reveal: %+v, %v", view, err)
	}
	remote("POST", path+"/reveal", strings.NewReader(`{"path":"docs/first draft.txt"}`), 403)
}
