package main_test

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Muse Code is an official ACP program with one account: it is found through a new session and looked up again
// without a session log, and removed even after the person uninstalls the program.
func TestMuseCLI(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	bin := filepath.Join(testdir.New(t), "bin")
	if err := os.MkdirAll(bin, 0700); err != nil {
		t.Fatal(err)
	}
	program := filepath.Join(bin, filepath.Base(binaryPath("muse")))
	if err := installAgents(); err != nil {
		t.Fatal(err)
	}
	env := func() *testConsole {
		return startConsole(t, home, profile, "", "PATH="+bin+string(os.PathListSeparator)+pathWithoutMuse(), "META_API_KEY=foreign")
	}
	c := env()
	museCheckInstalls(t, c, program)
	museSignsInAndModels(t, c, home, profile)
	museTalksAndResumes(t, c, env, home, program, profile)
}

// pathWithoutMuse leaves out the folders of a Muse Code that this PC really has, which the test must neither find nor run.
func pathWithoutMuse() string {
	dirs := slices.DeleteFunc(filepath.SplitList(os.Getenv("PATH")), func(dir string) bool {
		_, err := exec.LookPath(filepath.Join(dir, "muse"))
		return err == nil
	})
	return strings.Join(dirs, string(os.PathListSeparator))
}

// museCheckInstalls sees the install instructions, puts the program in place and checks again. Checking rereads the real
// PATH of this PC, so the check while the program is missing is left to the test of the screen.
func museCheckInstalls(t *testing.T, c *testConsole, program string) {
	t.Helper()
	provider := func() map[string]any {
		t.Helper()
		var list struct {
			Providers []map[string]any `json:"providers"`
		}
		c.get("/api/accounts", &list)
		for _, p := range list.Providers {
			if p["id"] == "muse-cli" {
				return p
			}
		}
		t.Fatal("muse-cli is not listed")
		return nil
	}
	install, ok := provider()["install"].(map[string]any)
	if !ok {
		t.Fatal("a program that is not on this PC has install instructions")
	}
	command, windows := "curl -fsSL https://dev.meta.ai/install.sh | bash", runtime.GOOS == "windows"
	if windows {
		command = `irm https://dev.meta.ai/install.ps1 | iex`
	}
	if install["command"] != command || install["docs"] != "https://dev.meta.ai/docs/muse-code" || install["windows"] != windows {
		t.Fatalf("install: %v", install)
	}
	if err := copyExecutable(binaryPath("muse"), program); err != nil {
		t.Fatal(err)
	}
	if got := string(c.call("POST", "/api/accounts/check-install", wire{"provider": "muse-cli"}, 200)); !strings.Contains(got, `"installed":true`) {
		t.Fatalf("check after install: %s", got)
	}
	if _, still := provider()["install"]; still {
		t.Fatal("install instructions left after the program is there")
	}
}

func museSignsInAndModels(t *testing.T, c *testConsole, home, profile string) {
	t.Helper()
	dir := filepath.Join(profile, ".theora", "secrets", "cli-accounts", "muse-cli", "muse-cli")
	// Login checks a session with no log, and so does the model lookup.
	musePrintedLogin(t, c, home, dir)
	if _, err := os.Stat(filepath.Join(dir, "fixture-login")); err != nil {
		t.Fatal("login did not keep the account", err)
	}
	checks := inspectLog(t, home)
	if len(checks) == 0 || checks[0] != "acp --no-session-log" {
		t.Fatalf("status check did not pass --no-session-log: %v", checks)
	}
	c.listChatModels()
	if got := inspectLog(t, home); len(got) < len(checks)+1 {
		t.Fatalf("model lookup did not pass --no-session-log: %v", got)
	}
	models := string(c.call("GET", "/api/models/used", nil, 200))
	for _, part := range []string{`"provider":"muse-cli"`, `"model":"muse-test"`, `"model":"muse-big"`, `"efforts":["low","high"]`} {
		if !strings.Contains(models, part) {
			t.Fatal(models)
		}
	}
}

// musePrintedLogin sees the page and the code that Muse Code prints, calls the login off once, and then approves it.
func musePrintedLogin(t *testing.T, c *testConsole, home, dir string) {
	t.Helper()
	approve := make(chan struct{})
	server := testdir.Server(t, func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-approve:
		case <-r.Context().Done():
		}
	})
	held := filepath.Join(home, "data", "muse-login-held")
	testdir.Write(t, held, server)
	events := c.events(t.Context(), "")
	login := func(want int) <-chan error {
		done := make(chan error, 1)
		go func() {
			_, err := c.request("POST", "/api/accounts", wire{"provider": "muse-cli"}, want)
			done <- err
		}()
		waitConsole(t, events, "the page and the code of Muse Code", func() bool {
			rows := string(c.call("GET", "/api/accounts", nil, 200))
			return strings.Contains(rows, `"url":"https://auth.meta.com/oauth/device/?code=ABCD-2345","code":"ABCD-2345"`)
		})
		return done
	}
	canceled := login(400)
	c.call("DELETE", "/api/accounts/login", nil, 200)
	if err := <-canceled; err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("a login that was called off left its folder", err)
	}
	approved := login(200)
	close(approve)
	if err := <-approved; err != nil {
		t.Fatal(err)
	}
	if rows := string(c.call("GET", "/api/accounts", nil, 200)); strings.Contains(rows, "ABCD-2345") || !strings.Contains(rows, `"account":"muse-cli"`) {
		t.Fatalf("after the login: %s", rows)
	}
	if err := os.Remove(held); err != nil {
		t.Fatal(err)
	}
}

func museTalksAndResumes(t *testing.T, c *testConsole, env func() *testConsole, home, program, profile string) {
	t.Helper()
	dir := filepath.Join(profile, ".theora", "secrets", "cli-accounts", "muse-cli", "muse-cli")
	events := c.events(t.Context(), "")
	path := c.createWithModel(projectRepo(t), "first-message", "full", modelTarget("muse-cli", "muse-test"))
	c.waitReply(events, path, "agent reply")
	before := len(inspectLog(t, home))
	c.quit()
	c = env()
	events = c.events(t.Context(), "")
	c.sendMessage(path, "next-message")
	c.waitReply(events, path, "resumed")
	if got := inspectLog(t, home); len(got) != before {
		t.Fatalf("a conversation or resume used the check session: %v", got)
	}
	// One account only: a second login replaces the first instead of adding another.
	c.call("POST", "/api/accounts", wire{"provider": "muse-cli"}, 200)
	var list struct {
		Accounts []struct{ Account string } `json:"accounts"`
	}
	c.get("/api/accounts", &list)
	if len(list.Accounts) != 1 || list.Accounts[0].Account != "muse-cli" {
		t.Fatalf("muse-cli accounts: %+v", list.Accounts)
	}
	// Signs out through the official command, which removes the login; the account no longer answers a session.
	if err := os.Remove(filepath.Join(dir, "fixture-login")); err != nil {
		t.Fatal(err)
	}
	if rows := string(c.call("GET", "/api/accounts", nil, 200)); !strings.Contains(rows, "muse-cli 로그인 상태 확인 실패") || !strings.Contains(rows, "프로그램에 로그인이 필요합니다") {
		t.Fatalf("signed out account: %s", rows)
	}
	// The program went first: the account still goes, with no logout to run.
	if err := os.Remove(program); err != nil {
		t.Fatal(err)
	}
	if rows := string(c.call("GET", "/api/accounts", nil, 200)); !strings.Contains(rows, "이 PC에 Muse Code가 없습니다") {
		t.Fatalf("missing program: %s", rows)
	}
	c.call("DELETE", "/api/accounts/muse-cli", nil, 200)
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("muse account folder retained", err)
	}
	// Put back, the official logout runs and removes the account.
	if err := copyExecutable(binaryPath("muse"), program); err != nil {
		t.Fatal(err)
	}
	c.call("POST", "/api/accounts", wire{"provider": "muse-cli"}, 200)
	c.call("DELETE", "/api/accounts/muse-cli", nil, 200)
	if _, err := os.Stat(filepath.Join(dir, "fixture-login")); !os.IsNotExist(err) {
		t.Fatal("logout did not run the program", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("muse account folder retained after logout", err)
	}
}

func inspectLog(t *testing.T, home string) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(home, "data", "muse-inspect"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	text := strings.TrimSpace(string(data))
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}
