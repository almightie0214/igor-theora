package main_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behavior 90: asking for help shows the supported commands and their argument forms.
func TestProcessHelp(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	out, err := childCLI(t, home, profile, "", "-h").CombinedOutput()
	if err != nil {
		t.Fatalf("help: %v: %s", err, out)
	}
	for _, form := range []string{"console [--port N]", "task add <file>", "run <task-id>", "status [task-id]", "tell <task-id>", "login <provider>", "logout <", "models [provider]"} {
		if !strings.Contains(string(out), form) {
			t.Errorf("missing %q in help: %s", form, out)
		}
	}
}

// Behavior 91: status finds the installed home's Tasks from another directory and explains how to select a home outside an installation.
func TestProcessInstalledStatus(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	id := registerTask(t, home, profile, projectRepo(t), "Publish the note", "The note is ready")
	cwd := testdir.New(t)
	cmd := childCLI(t, home, profile, "", "status")
	cmd.Dir = cwd
	cmd.Env = slices.DeleteFunc(cmd.Env, func(entry string) bool {
		key, _, _ := strings.Cut(entry, "=")
		return strings.EqualFold(key, "THEORA_HOME")
	})
	installed := filepath.Join(home, "bin", filepath.Base(cmd.Path))
	if err := os.Mkdir(filepath.Dir(installed), 0700); err != nil {
		t.Fatal(err)
	}
	testdir.CleanupBinary(t, installed)
	if err := copyExecutable(cmd.Path, installed); err != nil {
		t.Fatal(err)
	}
	status := exec.CommandContext(t.Context(), installed, "status")
	status.Dir, status.Env = cwd, cmd.Env
	out, err := status.CombinedOutput()
	if err != nil || !slices.Contains(strings.Fields(string(out)), id) || !strings.Contains(string(out), "Edition note") {
		t.Fatalf("installed status: %v: %s", err, out)
	}
	out, err = cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "THEORA_HOME") {
		t.Fatalf("status outside installation: %v: %s", err, out)
	}
}

// Behavior H1: status and the console's initial account read locate the malformed settings.
func TestProcessBrokenSettings(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	path := filepath.Join(home, "config", "theora.json")
	testdir.Write(t, path, "{\n  !\n}")
	want := path + ":2:3:"
	out, err := childCLI(t, home, profile, "", "status").CombinedOutput()
	if err == nil || !strings.Contains(string(out), want) {
		t.Errorf("status: %s (%v)", out, err)
	}
	c := runConsole(t, home, "", childCLI(t, home, profile, "", "console"), nil)
	var health struct {
		PortError string `json:"port_error"`
	}
	c.waitCleanup()
	c.get("/api/health", &health)
	if !strings.Contains(health.PortError, want) {
		t.Fatalf("missing port setting error: %q", health.PortError)
	}
	if unread := string(c.call("GET", "/api/problems", nil, 200)); !strings.Contains(unread, "theora.json") || !strings.Contains(unread, ":2:3:") {
		t.Fatalf("unread settings: %s", unread)
	}
	var result struct{ Error string }
	if err := json.Unmarshal(c.call("GET", "/api/accounts", nil, 500), &result); err != nil || !strings.Contains(result.Error, want) {
		t.Fatalf("console: %q (%v)", result.Error, err)
	}
	c.quit()
	if original, err := os.ReadFile(path); err != nil || string(original) != "{\n  !\n}" {
		t.Fatalf("broken settings changed: %q (%v)", original, err)
	}
	// An explicit test port must bypass even an unreadable port setting.
	const invalidPort = `{"console_port":"invalid"}`
	testdir.Write(t, path, invalidPort)
	restarted := startConsole(t, home, profile, testdir.ModelServer(t, testdir.Turns()))
	restarted.waitCleanup()
	health.PortError = ""
	restarted.get("/api/health", &health)
	if health.PortError != "" {
		t.Fatalf("explicit port read the home setting: %s", health.PortError)
	}
	restarted.quit()
	if original, err := os.ReadFile(path); err != nil || string(original) != invalidPort {
		t.Fatalf("explicit port changed settings: %q (%v)", original, err)
	}
}

// Behavior 92: starting a console prints a reachable address and a second start reports the existing address.
func TestProcessConsoleAddress(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	c := runConsole(t, home, "", childCLI(t, home, profile, "", "console"), nil)
	checkSavedPort(t, c)
	var health struct{ OK bool }
	c.get("/api/health", &health)
	if !health.OK {
		t.Fatal("console unavailable at the printed address")
	}
	checkConsolePort(t, c, profile)
	second := childCLI(t, home, profile, "", "console", "--port", "0")
	activity := make(testdir.OutputActivity, 1)
	var out bytes.Buffer
	output := io.MultiWriter(&out, activity)
	second.Stdout, second.Stderr = output, output
	if err := second.Start(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := testdir.IdleContext(t.Context(), activity, 10*time.Second, processActivity(second.Process))
	defer cancel()
	stop := context.AfterFunc(ctx, func() { second.Process.Kill() })
	err := second.Wait()
	stop()
	if ctx.Err() != nil || !slices.Contains(strings.Fields(out.String()), c.base) {
		t.Fatalf("second console: %v (%v): %s", err, context.Cause(ctx), &out)
	}
}

// The lock's first byte is inaccessible to other processes on Windows.
func checkConsolePort(t *testing.T, c *testConsole, profile string) {
	t.Helper()
	f, err := os.Open(filepath.Join(c.home, "data", "console.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.NewSectionReader(f, 1, 64))
	if err != nil {
		t.Fatal(err)
	}
	text := strings.TrimSuffix(string(data), "\n")
	port, err := strconv.ParseUint(text, 10, 16)
	if err != nil || port == 0 || c.base != "http://127.0.0.1:"+text {
		t.Fatalf("published port %q, console %q", text, c.base)
	}
	for _, invalid := range []string{"-1", "65536", "127.0.0.1:0", "0x2000"} {
		out, err := childCLI(t, c.home, profile, "", "console", "--port", invalid).CombinedOutput()
		if err == nil || !bytes.Contains(out, []byte("65535")) {
			t.Fatalf("expected a port error for %q, got %s", invalid, out)
		}
	}
}

func checkSavedPort(t *testing.T, c *testConsole) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(c.home, "config", "theora.json"))
	if err != nil {
		t.Fatal(err)
	}
	var settings struct {
		Port uint16 `json:"console_port"`
	}
	if err := json.Unmarshal(data, &settings); err != nil || c.base != "http://127.0.0.1:"+strconv.Itoa(int(settings.Port)) {
		t.Fatalf("saved port %d, printed address %s: %v", settings.Port, c.base, err)
	}
}

// Only a remembered port can be replaced when busy. Explicit ports must fail.
func TestProcessConsolePortBusy(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	addr := listener.Addr().String()
	port := listener.Addr().(*net.TCPAddr).Port
	cmd := childCLI(t, home, profile, "", "console", "--port", strconv.Itoa(port))
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), addr) {
		t.Fatalf("expected a bind error for %s, got %v", addr, err)
	}
	path := filepath.Join(home, "config", "theora.json")
	testdir.WriteJSON(t, path, map[string]int{"console_port": port})
	lines := make(chan string, 16)
	moved := runConsole(t, home, "", childCLI(t, home, profile, "", "console"), lines)
	if moved.base == "http://"+addr {
		t.Fatal("console reported the occupied port")
	}
	checkSavedPort(t, moved)
	watcherDiagnostic(t, moved, lines, "폰 연결 포트가 바뀌었습니다")
	watcherDiagnostic(t, moved, lines, "tailscale serve --bg "+moved.base)
	moved.stop()

	// A remembered high port must win over the lower port we just freed.
	testdir.WriteJSON(t, path, map[string]int{"console_port": port})
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	restarted := runConsole(t, home, "", childCLI(t, home, profile, "", "console"), nil)
	if restarted.base != "http://"+addr {
		t.Fatalf("expected remembered port %d, got %s", port, restarted.base)
	}
	checkSavedPort(t, restarted)
}

// Behavior 93: the login link authenticates a client, which may open it again, and the console refuses what another site asks for.
// No console page lets a frame load a URL, so a drawing (a srcdoc frame) cannot move itself to another site.
func TestProcessConsoleLogin(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	c := startConsole(t, home, profile, "")
	c.get("/api/tasks", new([]any))
	checkLoginCodes(t, c)
	checkAdditionalLogin(t, c, profile)
	// The page body comes from the web build, which a Go build does not produce, so a signed-in
	// page is checked only for getting past the login; the frame policy is set either way.
	for _, page := range []struct {
		client   *http.Client
		path     string
		signedIn bool
	}{{c.client, "/", true}, {c.client, "/c/spring/panel/canvas", true}, {&http.Client{Transport: c}, "/", false}} {
		resp, err := page.client.Get(c.base + page.path)
		if err != nil {
			t.Fatal(err)
		}
		if (resp.StatusCode == http.StatusUnauthorized) == page.signedIn || resp.Header.Get("Content-Security-Policy") != "frame-src blob:" {
			t.Errorf("%s: %s, Content-Security-Policy %q", page.path, responseDetail(resp), resp.Header.Get("Content-Security-Policy"))
		}
		resp.Body.Close()
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, c.base+"/api/conversations", strings.NewReader(`{"mode":"auto"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", "https://other.example")
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("cross-origin change: %s", responseDetail(resp))
	}
	// The cookie now belongs to this console, but the open page was editing on another one.
	change, err := http.NewRequestWithContext(t.Context(), http.MethodPut, c.base+"/api/drafts", strings.NewReader(`{"input":{"text":"private"}}`))
	if err != nil {
		t.Fatal(err)
	}
	change.Header.Set("Content-Type", "application/json")
	change.Header.Set("Origin", c.base)
	change.Header.Set("Theora-Console", "previous")
	result, err := c.client.Do(change)
	if err != nil {
		t.Fatal(err)
	}
	result.Body.Close()
	if result.StatusCode != http.StatusUnauthorized {
		t.Errorf("draft from a different console: %s", result.Status)
	}
	checkOtherSites(t, c)
	checkUnusedLogin(t, c, profile)
}

// checkOtherSites asks, with the login cookie, for what a browser asks for on behalf of a page of another site: a link
// brings the person to a page of the console, and nothing else is answered.
func checkOtherSites(t *testing.T, c *testConsole) {
	t.Helper()
	for _, ask := range []struct {
		path, site, mode, dest string
		refused                bool
	}{
		{"/", "none", "navigate", "document", false},
		{"/now", "cross-site", "navigate", "document", false},
		{"/api/health", "same-origin", "cors", "empty", false},
		{"/now", "cross-site", "navigate", "iframe", true},
		{"/manifest.webmanifest", "cross-site", "no-cors", "image", true},
		{"/api/health", "cross-site", "no-cors", "script", true},
		{"/api/health", "same-site", "no-cors", "image", true},
		{"/api/health", "cross-site", "navigate", "document", true},
	} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, c.base+ask.path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Sec-Fetch-Site", ask.site)
		req.Header.Set("Sec-Fetch-Mode", ask.mode)
		req.Header.Set("Sec-Fetch-Dest", ask.dest)
		resp, err := c.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode == http.StatusUnauthorized || (resp.StatusCode == http.StatusForbidden) != ask.refused {
			t.Errorf("%+v: %s", ask, responseDetail(resp))
		}
		resp.Body.Close()
	}
}

// checkLoginReason fails unless the console says why the client is not signed in.
func checkLoginReason(t *testing.T, c *testConsole, address, cookie, want string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, address, nil)
	if err != nil {
		t.Fatal("invalid address")
	}
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: "theora_console", Value: cookie})
	}
	resp, err := (&http.Client{Transport: c}).Do(req)
	if err != nil {
		t.Fatal("cannot open the address")
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusUnauthorized || !bytes.Contains(body, []byte(want)) || !bytes.Contains(body, []byte("개발용")) || !bytes.Contains(body, []byte("theora console link")) {
		t.Errorf("login instructions without %q: %s", want, body)
	}
	page := address == c.base+"/" || address == c.base+"/c/spring"
	if bytes.Contains(body, []byte("다시 확인")) != page || bytes.Contains(body, []byte("<script")) != page || bytes.Contains(body, []byte(`id="root"`)) {
		t.Error("only a console page should offer to check again, without serving the console")
	}
}

// Exercise issuance without a browser cookie and race independent browsers
// for the same link. Never print either the code or the file secret.
func checkLoginCodes(t *testing.T, c *testConsole) {
	t.Helper()
	token, err := os.ReadFile(filepath.Join(c.home, "config", "console-token"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(c.login, c.base+"/login?code=") || strings.Contains(c.login, string(token)) {
		t.Fatal("console printed the permanent credential")
	}
	client := http.Client{Transport: c, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	redeem := func(link string) int {
		req, err := http.NewRequestWithContext(t.Context(), "GET", link, nil)
		if err != nil {
			return 0
		}
		resp, err := client.Do(req)
		if err != nil {
			return 0
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusSeeOther && len(resp.Cookies()) != 1 {
			return 0
		}
		return resp.StatusCode
	}
	if redeem(c.login) != 401 || redeem(c.base+"/login?token="+string(token)) != 401 {
		t.Fatal("a used link or permanent token logged in")
	}
	c.call("POST", "/api/desktop/login", nil, 403)
	resp := c.desktopRequest("POST", "login")
	var path string
	if json.NewDecoder(resp.Body).Decode(&path) != nil || !strings.HasPrefix(path, "/login?code=") || strings.Contains(path, string(token)) {
		t.Fatal("no one-time login code")
	}
	results := make(chan int, 8)
	for range cap(results) {
		go func() { results <- redeem(c.base + path) }()
	}
	accepted := 0
	for range cap(results) {
		switch <-results {
		case 303:
			accepted++
		case 401:
		default:
			t.Fatal("unexpected redemption response")
		}
	}
	if accepted != 1 {
		t.Fatalf("accepted %d logins for one code", accepted)
	}
}

func checkUnusedLogin(t *testing.T, c *testConsole, profile string) {
	t.Helper()
	resp := c.desktopRequest("POST", "login")
	var unused string
	if err := json.NewDecoder(resp.Body).Decode(&unused); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	c.stop()
	next := startConsole(t, c.home, profile, "")
	response, err := (&http.Client{Transport: next}).Get(next.base + unused)
	if err != nil {
		t.Fatal("cannot reach restarted console")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatal("restarted server accepted a code from an earlier process")
	}
}

func checkAdditionalLogin(t *testing.T, c *testConsole, profile string) {
	t.Helper()
	checkLoginReason(t, c, c.login, "", "이미 사용했거나")
	resp, err := c.client.Get(c.login)
	if err != nil {
		t.Fatal("cannot open used address")
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		t.Error("a signed-in browser could not open its used address again")
	}
	checkLoginReason(t, c, c.base+"/", "", "이 브라우저에 로그인 정보가 없습니다")
	checkLoginReason(t, c, c.base+"/c/spring", "", "이 브라우저에 로그인 정보가 없습니다")
	checkLoginReason(t, c, c.base+"/api/health", "other", "이 콘솔과 맞지 않습니다")
	out, err := childCLI(t, c.home, profile, "", "console", "link").Output()
	if err != nil {
		t.Fatal(err)
	}
	line, rest, _ := strings.Cut(string(out), "\n")
	if !strings.HasPrefix(line, c.base+"/login?code=") || line == c.login {
		t.Fatal("no new console address")
	}
	checkNewAddress(t, c, line)
	for _, part := range strings.Fields(rest) {
		if strings.HasPrefix(part, "/login?code=") {
			checkNewAddress(t, c, c.base+part)
			c.get("/api/health", new(map[string]any))
			return
		}
	}
	t.Fatal("phone login missing")
}

func checkNewAddress(t *testing.T, c *testConsole, line string) {
	t.Helper()
	client := http.Client{Transport: c, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for _, want := range []int{303, 401} {
		r, e := client.Get(line)
		if e != nil {
			t.Fatal("login failed")
		}
		r.Body.Close()
		if r.StatusCode != want {
			t.Fatalf("new login %s", r.Status)
		}
		// Safari does not send a SameSite cookie from a tab that it brings back.
		if want == 303 && (len(r.Cookies()) != 1 || strings.Contains(r.Header.Get("Set-Cookie"), "SameSite")) {
			t.Error("the login cookie has a SameSite")
		}
	}
}
