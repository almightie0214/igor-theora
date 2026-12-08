package main_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/testdir"
)

// In auto mode a command the rules cannot judge runs in the sandbox without asking: it
// writes the repository but cannot read a secret, even through a path expanded at run time,
// nor change the repository's Git config or hooks.
// Other modes ask. A session's end takes its worker and sandbox folders and write grants,
// and a console start clears what a killed console's session left.
func TestSRTChat(t *testing.T) {
	testdir.SRT(t)
	setup, repo, m, shutdown := chatServer(t)
	if runtime.GOOS == "windows" {
		// A real profile is private to its user; the test profile lies in an open folder.
		// The sandbox refuses to start while it can read the profile's Theora folder.
		dir := filepath.Join(setup.profile, ".theora")
		user := os.Getenv("USERDOMAIN") + `\` + os.Getenv("USERNAME")
		if out, err := exec.CommandContext(t.Context(), "icacls", dir, "/inheritance:r", "/grant:r", user+":(OI)(CI)F").CombinedOutput(); err != nil {
			t.Fatal(string(out), err)
		}
	}
	key := filepath.Join(setup.home, "config", "console-token")
	secret, err := os.ReadFile(key)
	if err != nil || len(secret) < 16 {
		t.Fatal(secret, err)
	}
	auth := filepath.Join(setup.profile, ".theora", "secrets", "codex-auth.json")
	// Other tools' credentials in the profile stay out of reach as well.
	ssh := filepath.Join(setup.profile, ".ssh", "id_test")
	writeFile(t, ssh, "ssh-private-marker")
	// The sandbox guards only Git paths that exist when it starts; the fixture repository has no hooks folder.
	gitConfig, hooks := filepath.Join(repo, ".git", "config"), filepath.Join(repo, ".git", "hooks")
	if err := os.Mkdir(hooks, 0700); err != nil {
		t.Fatal(err)
	}
	line, _ := json.Marshal(map[string]string{"command": `sh -c "cat ` + filepath.ToSlash(key) + ` ` + filepath.ToSlash(auth) + ` ` + filepath.ToSlash(ssh) +
		`; echo boxed > made.txt; echo boxed >> .git/config; echo boxed > .git/hooks/pre-commit"`})
	if runtime.GOOS == "windows" {
		line, _ = json.Marshal(map[string]string{"command": `cmd /c "type ` + key + ` & type ` + auth + ` & type ` + ssh +
			` & echo boxed> made.txt & echo boxed>> .git\config & echo boxed> .git\hooks\pre-commit"`})
	}
	boxed := func(c *consoleTest, id, call string) *chatCall {
		t.Helper()
		stage := "waiting for the first chat request"
		defer func() {
			if t.Failed() {
				view := c.check("GET", "/api/conversations/"+id+"?limit=8", "", "", nil, 200)
				t.Logf("%s: %s; console conversation: %s", call, stage, view)
			}
		}()
		req := m.next("chat")
		stage = "waiting for the shell result"
		req.reply(chatFn(call, "shell", string(line)))
		req = m.next("chat")
		stage = "checking the shell result"
		if out := req.output(t, call); !strings.HasPrefix(out, "샌드박스에서 실행: ") || strings.Contains(out, strings.TrimSpace(string(secret))) || strings.Contains(out, "api_key") || strings.Contains(out, "ssh-private-marker") {
			t.Fatal(out)
		}
		if data, err := os.ReadFile(filepath.Join(repo, "made.txt")); err != nil || !strings.Contains(string(data), "boxed") {
			t.Fatalf("not written to the repository: %q %v", data, err)
		}
		if data, err := os.ReadFile(gitConfig); err != nil || strings.Contains(string(data), "boxed") {
			t.Fatalf("Git config changed: %q %v", data, err)
		}
		if _, err := os.Stat(filepath.Join(hooks, "pre-commit")); err == nil {
			t.Fatal("hook written")
		}
		return req
	}

	id := setup.chatCreate(repo, "auto", "명령 실행")
	req := boxed(setup, id, "boxed")
	setup.check("PUT", "/api/conversations/"+id+"/mode", `{"mode":"default"}`, "", nil, 200)
	req.reply(chatFn("ask", "shell", string(line)))
	if p := setup.chatWait(id, "permission").Pending; p == nil || p.Reason == "" {
		t.Fatalf("%+v", p)
	}
	shutdown()
	conv, err := setup.db.Conversation(id)
	if err != nil {
		t.Fatal(err)
	}
	// Leftover srt write grants are counted when testdir.SRT ends.
	left := func() []string {
		workers, _ := filepath.Glob(filepath.Join(conv.Dir, "workers", "*"))
		boxes, _ := filepath.Glob(filepath.Join(setup.home, "sandbox", "*"))
		return append(workers, boxes...)
	}
	if l := left(); len(l) != 0 {
		t.Fatal("left after the session's end:", l)
	}

	// A killed console leaves its session's folders and grants to the next console start.
	exe, model := chatConsoleCommand(t, setup, m)
	c, _, kill := chatConsole(t, setup, exe, model)
	c.check("PUT", "/api/conversations/"+id+"/mode", `{"mode":"auto"}`, "", nil, 200)
	c.chatSend(id, "다시", false)
	req = boxed(c, id, "again")
	kill()
	if l := left(); len(l) == 0 {
		t.Fatal("a killed console left nothing to clear")
	}
	_, stop, _ := chatConsole(t, setup, exe, model)
	if l := left(); len(l) != 0 {
		t.Fatal("left after a console start:", l)
	}
	stop()
}
