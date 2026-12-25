package main_test

import (
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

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
	if err := copyWindowProgram(os.Args[0], filepath.Join(bin, program)); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	selected := fileManager(t, bin, done)
	defer close(done)
	searchPath := "PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH")
	model := testdir.ModelServer(t, func(*http.Request, codex.Request) (codex.Response, error) { return testdir.Text("Ready."), nil })
	c := startConsole(t, home, profile, model, searchPath)
	path := c.createConversationWithMode(repo, "Hello", "full")
	var view struct {
		Folder    string
		CanReveal bool `json:"can_reveal"`
	}
	c.get(path, &view)
	full := filepath.Join(view.Folder, file)
	if !view.CanReveal {
		t.Fatal("local view should allow reveal")
	}
	checkCopiedPath(t, c, path, file, view.Folder)
	checkRemoteReveal(t, c, path)
	checkRawPage(t, c, path, view.Folder)
	c.call("POST", path+"/reveal", map[string]string{"path": "missing.txt", "as": "folder"}, 404)
	// Told to open one of these, the system would run it.
	for _, script := range []string{"run.bat", "run.js"} {
		testdir.Write(t, filepath.Join(repo, script), "exit")
		if body := c.call("POST", path+"/reveal", map[string]string{"path": script, "as": "program"}, 400); !strings.Contains(string(body), "실행될 수 있어") {
			t.Fatal(string(body))
		}
	}
	// Keep the file manager open through the next exclusive conversation read.
	if !hasDesktopShell() {
		body := c.call("POST", path+"/reveal", map[string]string{"path": file, "as": "folder"}, 400)
		if !strings.Contains(string(body), "Windows 바탕 화면 셸") {
			t.Fatal(string(body))
		}
		return
	}
	c.call("POST", path+"/reveal", map[string]string{"path": file, "as": "folder"}, 200)
	want := filepath.Dir(full)
	if runtime.GOOS == "windows" {
		want = "/select," + full
	}
	got := receive(t, selected, consoleEvents{activity: c.activity}, "file manager")
	if got.args != want {
		t.Fatalf("file manager received %q, want %q", got.args, want)
	}
	if runtime.GOOS == "windows" && (got.parent == 0 || got.parent == c.process.Pid) {
		t.Fatalf("file manager launched inside console: parent %d", got.parent)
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

// A page of the project opened at the console's address could call the console.
func checkRawPage(t *testing.T, c *testConsole, endpoint, repo string) {
	t.Helper()
	testdir.Write(t, filepath.Join(repo, "docs/page.html"), "<script>fetch('/api/conversations')</script>")
	resp, err := c.client.Get(c.base + endpoint + "/raw?path=docs/page.html")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if h := resp.Header; resp.StatusCode != 200 || h.Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(h.Get("Content-Disposition"), "attachment") ||
		h.Get("Content-Security-Policy") != "sandbox" || h.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("page of the project is served as %v", h)
	}
}

type revealLaunch struct {
	args   string
	parent int
}

// A console program started by the desktop shell gets its console from the default terminal app and
// does not run until that app answers, which a busy computer delays without limit. A file manager is
// a window program, so its stand-in is marked as one.
func copyWindowProgram(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		const headerAt, subsystem, window = 0x3c, 24 + 68, 2
		header := binary.LittleEndian.Uint32(data[headerAt:])
		binary.LittleEndian.PutUint16(data[header+subsystem:], window)
	}
	return testdir.WriteProgram(dst, data)
}

// The desktop shell does not inherit the console's environment.
func runFileManager() {
	exe, err := os.Executable()
	if err != nil {
		os.Exit(2)
	}
	address, err := os.ReadFile(filepath.Join(filepath.Dir(exe), "receiver"))
	if err != nil {
		os.Exit(2)
	}
	req, err := http.NewRequest("POST", string(address), strings.NewReader(strings.Join(os.Args[1:], "\n")))
	if err != nil {
		os.Exit(2)
	}
	req.Header.Set("X-Parent", strconv.Itoa(os.Getppid()))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		os.Exit(2)
	}
	resp.Body.Close()
}

func fileManager(t *testing.T, bin string, done <-chan struct{}) <-chan revealLaunch {
	t.Helper()
	selected := make(chan revealLaunch, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		args, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		parent, _ := strconv.Atoi(r.Header.Get("X-Parent"))
		select {
		case selected <- revealLaunch{string(args), parent}:
		case <-done:
		}
		<-done
	}))
	t.Cleanup(server.Close)
	testdir.Write(t, filepath.Join(bin, "receiver"), server.URL)
	return selected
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
	remote("POST", path+"/reveal", strings.NewReader(`{"path":"docs/first draft.txt","as":"folder"}`), 403)
}
