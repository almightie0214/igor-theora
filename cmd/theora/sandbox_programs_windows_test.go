package main_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behavior F14: the sandbox can run a profile PATH executable, uv Python and log a different checkout.
func TestSRTProfilePrograms(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	home, profile := configuredHome(t)

	bin := filepath.Join(profile, "bin")
	if err := fileio.EnsurePrivateDirectory(bin); err != nil {
		t.Fatal(err)
	}
	cat, err := exec.LookPath("where.exe")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(cat)
	if err != nil {
		t.Fatal(err)
	}
	testdir.Write(t, filepath.Join(bin, "locate-fixture.exe"), string(data))
	searchPath := "PATH=" + strings.Join([]string{bin, filepath.Join(profile, ".theora"), os.Getenv("PATH")}, string(os.PathListSeparator))
	// Block inherited CREATOR OWNER grants only in the writable checkout.
	repo := filepath.Join(testdir.New(t), "project")
	if err := fileio.EnsurePrivateDirectory(repo); err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(repo, os.DirFS(filepath.Join(fixtureDir, "seed"))); err != nil {
		t.Fatal(err)
	}
	other := projectRepo(t)
	py := testdir.PrivateTempCommand(t, profile, repo)
	line := fmt.Sprintf(`locate-fixture.exe locate-fixture.exe && %s && git -C "%s" log -1 --format=%%s`, py, other)
	provider := make(chatProvider)
	model := testdir.ModelServer(t, provider.chatServe)
	calls := []codex.Item{testdir.Call("shell", "command", line), testdir.Call("shell", "command", "echo second-result"),
		testdir.Call("shell", "command", "echo background", "background", true), testdir.Call("shell_output", "id", 1)}
	api := startConsole(t, home, profile, model, searchPath)
	c := &sandboxChat{testConsole: api, home: home, profile: profile, repo: repo, eventsCh: api.events(t.Context(), ""), provider: provider}
	defer c.stop()
	c.path = c.createConversationWithMode(repo, "Programs", "auto")
	receive(t, provider, c.eventsCh, "program request").reply <- testdir.Reply(calls...)
	result := receive(t, provider, c.eventsCh, "program results")
	var outputs []string
	for _, call := range calls {
		outputs = append(outputs, testdir.ToolOutput(result.input, call.CallID))
	}
	out := strings.Join(outputs, "\n")
	result.reply <- testdir.Text("Programs finished.")
	s := chatSession{testConsole: api, events: c.eventsCh, path: c.path}
	s.chatFinish("Programs")
	if count := strings.Count(out, "샌드박스 읽기 허락에서 제외한 프로필 폴더"); count != 1 || !strings.HasPrefix(out, "샌드박스 읽기 허락에서 제외한 프로필 폴더") {
		t.Fatalf("sandbox notice repeated %d times: %s", count, out)
	}
	for _, text := range []string{"second-result", "exit_code=0", "locate-fixture.exe", "private temp ready", "base"} {
		if !strings.Contains(out, text) {
			t.Fatalf("program result missing %q: %s", text, out)
		}
	}
	t.Log(outputs[0])
	c.call("PUT", c.path+"/mode", map[string]string{"mode": "full"}, 200)
	waitBoxes(t, home, profile, 0)
	testdir.CheckGrants(t, []string{home, profile})
}
