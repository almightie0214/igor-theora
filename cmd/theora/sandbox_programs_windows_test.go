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
	py := installFixturePython(t, profile)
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
	repo, other := projectRepo(t), projectRepo(t)
	line := fmt.Sprintf(`locate-fixture.exe locate-fixture.exe && "%s" -S -c "print('python in fixture')" && git -C "%s" log -1 --format=%%s`, py, other)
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
	for _, text := range []string{"second-result", "exit_code=0", "locate-fixture.exe", "python in fixture", "base"} {
		if !strings.Contains(out, text) {
			t.Fatalf("program result missing %q: %s", text, out)
		}
	}
}

// Copy only the executable and the standard library files needed to start Python.
func installFixturePython(t *testing.T, profile string) string {
	t.Helper()
	out, err := exec.Command("uv", "python", "find", "--managed-python", "--no-python-downloads").CombinedOutput()
	if err != nil {
		t.Fatalf("installed uv Python: %v: %s", err, out)
	}
	src := filepath.Dir(strings.TrimSpace(string(out)))
	dst := filepath.Join(profile, "AppData", "Roaming", "uv", "python", "fixture")
	if err := fileio.EnsurePrivateDirectory(filepath.Dir(dst)); err != nil {
		t.Fatal(err)
	}
	for _, pattern := range []string{"python.exe", "python*.dll", "vcruntime*.dll", "Lib/*.py", "Lib/encodings/*.py", "Lib/collections/*.py", "Lib/re/*.py"} {
		paths, err := filepath.Glob(filepath.Join(src, pattern))
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range paths {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			rel, err := filepath.Rel(src, path)
			if err != nil {
				t.Fatal(err)
			}
			testdir.Write(t, filepath.Join(dst, rel), string(data))
		}
	}
	return filepath.Join(dst, "python.exe")
}
