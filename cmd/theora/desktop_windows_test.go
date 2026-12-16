package main_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/testdir"
)

// A broken copy appears first in the inherited PATH. The configured programs
// must win both for the host and inside the sandbox.
func TestSRTDesktopTools(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	home, profile := configuredHome(t)
	broken := testdir.New(t)
	paths := map[string]string{}
	for name, file := range map[string]string{"node": "node.exe", "git": "git.exe", "srt": "theora-srt.cmd"} {
		path, err := exec.LookPath(file)
		if err != nil {
			t.Fatal(err)
		}
		paths[name] = path
		testdir.Write(t, filepath.Join(broken, file), "invalid program")
	}
	testdir.WriteJSON(t, filepath.Join(home, "config", "tools.json"), paths)
	env := "PATH=" + broken + ";" + os.Getenv("PATH")
	repo := projectRepo(t)
	provider := make(chatProvider)
	c := startConsole(t, home, profile, testdir.ModelServer(t, provider.chatServe), env)
	events := c.events(t.Context(), "")
	c.createConversationWithMode(repo, "Check tools", "auto")
	call := testdir.Call("shell", "command", "git --version && node --version && where theora-srt.cmd")
	receive(t, provider, events, "tool request").reply <- testdir.Reply(call)
	answer := receive(t, provider, events, "tool versions")
	out := testdir.ToolOutput(answer.input, call.CallID)
	answer.reply <- testdir.Text("Done.")
	if !strings.Contains(out, "git version") || !strings.Contains(out, "exit_code=0") || !strings.Contains(strings.ToLower(out), strings.ToLower(paths["srt"])) {
		t.Fatal(out)
	}
}
