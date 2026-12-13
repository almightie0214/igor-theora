package main_test

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestRevealConversationFile(t *testing.T) {
	home, profile := configuredHome(t)
	repo, bin := projectRepo(t), testdir.New(t)
	const file = "docs/first draft.txt"
	testdir.Write(t, filepath.Join(repo, file), "draft")
	program := "xdg-open"
	switch runtime.GOOS {
	case "windows":
		program = "explorer.exe"
	case "darwin":
		program = "open"
	}
	if err := copyExecutable(os.Args[0], filepath.Join(bin, program)); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(bin, "selected")
	t.Setenv("THEORA_TEST_REVEAL", log)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	model := testdir.ModelServer(t, func(*http.Request, codex.Request) (codex.Response, error) { return testdir.Text("Ready."), nil })
	c := startConsole(t, home, profile, model)
	path := c.createConversationWithMode(repo, "Hello", "full")
	var view struct {
		Repo      string
		CanReveal bool `json:"can_reveal"`
	}
	c.get(path, &view)
	full := filepath.Join(view.Repo, file)
	var copied struct{ Path string }
	c.get(path+"/file-path?path="+url.QueryEscape(file), &copied)
	if !view.CanReveal || copied.Path != full {
		t.Fatalf("local view %+v, copied %q, want %q", view, copied.Path, full)
	}

	checkRemoteReveal(t, c, path)
	c.call("POST", path+"/reveal", map[string]string{"path": "missing.txt"}, 404)
	c.call("POST", path+"/reveal", map[string]string{"path": "docs"}, 400)
	if _, err := os.Stat(log); !os.IsNotExist(err) {
		t.Fatalf("unexpected file manager invocation: %v", err)
	}
	c.call("POST", path+"/reveal", map[string]string{"path": file}, 200)
	want := filepath.Dir(full)
	if runtime.GOOS == "windows" {
		want = "/select," + full
	} else if runtime.GOOS == "darwin" {
		want = "-R\n" + full
	}
	if got, err := os.ReadFile(log); err != nil || string(got) != want {
		t.Fatalf("file manager received %q, want %q: %v", got, want, err)
	}
}

func checkRemoteReveal(t *testing.T, c *testConsole, path string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), "POST", c.base+path+"/reveal", strings.NewReader(`{"path":"docs/first draft.txt"}`))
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
	resp.Body.Close()
	if resp.StatusCode != 403 {
		t.Fatalf("remote reveal: %s", resp.Status)
	}
}
