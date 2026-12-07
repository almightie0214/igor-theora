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
// writes the repository but cannot read a secret, even through a path expanded at run time.
// Other modes ask. A session's end takes its worker and sandbox folders and write grants,
// and a console start clears what a killed console's session left.
func TestSRTChat(t *testing.T) {
	testdir.SRT(t)
	setup, repo, m, shutdown := chatServer(t)
	if runtime.GOOS == "windows" {
		// A real profile is private to its user; the test profile lies in an open folder.
		// The sandbox refuses to start while it can read the profile's Theora folder.
		dir := filepath.Join(os.Getenv("USERPROFILE"), ".theora")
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
	line, _ := json.Marshal(map[string]string{"command": `sh -c "cat ` + filepath.ToSlash(key) + `; echo boxed > made.txt"`})
	if runtime.GOOS == "windows" {
		line, _ = json.Marshal(map[string]string{"command": `cmd /c "type ` + key + ` & echo boxed> made.txt"`})
	}
	boxed := func(c *consoleTest, id string, req *chatCall, call string) *chatCall {
		t.Helper()
		req.reply(chatFn(call, "shell", string(line)))
		req = m.next("chat")
		if out := req.output(t, call); !strings.HasPrefix(out, "샌드박스에서 실행: ") || strings.Contains(out, strings.TrimSpace(string(secret))) {
			t.Fatal(out)
		}
		if data, err := os.ReadFile(filepath.Join(repo, "made.txt")); err != nil || !strings.Contains(string(data), "boxed") {
			t.Fatalf("not written to the repository: %q %v", data, err)
		}
		return req
	}

	id := setup.chatCreate(repo, "auto", "명령 실행")
	req := boxed(setup, id, m.next("chat"), "boxed")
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
	left := func() []string {
		workers, _ := filepath.Glob(filepath.Join(conv.Dir, "workers", "*"))
		boxes, _ := filepath.Glob(filepath.Join(setup.home, "sandbox", "*"))
		return append(append(workers, boxes...), append(testdir.KeptRoots(t, repo), testdir.KeptRoots(t, setup.home)...)...)
	}
	if l := left(); len(l) != 0 {
		t.Fatal("left after the session's end:", l)
	}

	// A killed console leaves its session's folders and grants to the next console start.
	exe, model := chatConsoleCommand(t, setup, m)
	c, _, kill := chatConsole(t, setup, exe, model)
	c.check("PUT", "/api/conversations/"+id+"/mode", `{"mode":"auto"}`, "", nil, 200)
	c.chatSend(id, "다시", false)
	req = boxed(c, id, m.next("chat"), "again")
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
