package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
)

// The same test binary supplies portable commands without a shell or network.
func TestGateCommandProcess(t *testing.T) {
	t.Parallel()
	if len(os.Args) < 3 || os.Args[len(os.Args)-2] != "gate-command-child" {
		return
	}
	dir, err := os.Getwd()
	if err != nil {
		os.Exit(4)
	}
	fmt.Println("cwd=" + dir)
	fmt.Println("stdout payload; secret=" + os.Getenv("THEORA_GATE_TEST_SECRET"))
	fmt.Fprintln(os.Stderr, "stderr payload")
	if os.Args[len(os.Args)-1] == "change-tree" {
		if err := os.WriteFile("new-source.txt", []byte("changed during gate\n"), 0600); err != nil {
			os.Exit(4)
		}
	}
	if os.Args[len(os.Args)-1] == "fail" {
		os.Exit(7)
	}
	os.Exit(0)
}

func TestGateCommand(t *testing.T) {
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	argv := func(mode string) []string {
		return []string{binary, "-test.run=^TestGateCommandProcess$", "--", "gate-command-child", mode}
	}
	t.Setenv("THEORA_GATE_TEST_SECRET", "must-not-leak")
	for _, mode := range []string{"pass", "fail", "missing", "invalid", "start-failure", "timeout"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			commands := [][]string{argv(mode), argv("second-command")}
			wantCode, wantExit := 0, 0
			timeout := config.Duration(90 * time.Minute)
			switch mode {
			case "fail":
				wantCode, wantExit = 1, 7
			case "invalid":
				wantCode = 2
			case "start-failure":
				commands[0] = []string{filepath.Join(dir, "absent-executable")}
				wantCode, wantExit = 1, -1
			case "timeout":
				timeout = config.Duration(time.Nanosecond)
				wantCode, wantExit = 1, -1
			}
			if mode != "missing" {
				data, err := json.Marshal(config.Gate{Commands: commands, Timeout: timeout})
				if err != nil {
					t.Fatal(err)
				}
				if mode == "invalid" {
					data = []byte(`{"commands":[],"unknown":true}`)
				}
				writeTestFile(t, filepath.Join(dir, "theora.gate.json"), string(data))
			}
			// --project must select the current tree without any Theora config.
			code, out, stderr := invoke(t, t.TempDir(), "gate", "--project", dir)
			if code != wantCode {
				t.Fatalf("exit=%d want=%d; out=%s stderr=%s", code, wantCode, out, stderr)
			}
			if wantCode == 2 {
				if out != "" || !strings.Contains(stderr, "theora.gate.json") {
					t.Fatalf("invalid file: out=%q stderr=%q", out, stderr)
				}
				return // No argv exists to execute or report for a missing/invalid file.
			}
			if mode == "missing" {
				if out != "theora.gate.json 없음: 검사 없음\n" || stderr != "" {
					t.Fatalf("missing file: out=%q stderr=%q", out, stderr)
				}
				return
			}
			assertGateCommandOutput(t, mode, dir, commands, wantExit, out, stderr)
		})
	}
}

func TestGateCommandWithoutFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := t.TempDir()
	code, out, stderr := invoke(t, dir, "gate")
	if code != 0 || out != "theora.gate.json 없음: 검사 없음\n" || stderr != "" {
		t.Fatalf("absent gate: %d %q %q", code, out, stderr)
	}
	for _, data := range []string{`{`, `{"commands":[]}`} {
		writeTestFile(t, filepath.Join(dir, "theora.gate.json"), data)
		code, out, stderr = invoke(t, dir, "gate")
		if code != 2 || out != "" || !strings.Contains(stderr, "parse theora.gate.json") {
			t.Fatalf("invalid gate: %d %q %q", code, out, stderr)
		}
	}
}

func TestGateCommandPrintsRevision(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, test := range []struct {
		mode        string
		first, last string
		code        int
	}{
		{"clean", "clean", "clean", 0},
		{"tracked", "dirty", "dirty", 0},
		{"untracked", "dirty", "dirty", 0},
		{"hidden-untracked", "dirty", "dirty", 0},
		{"change-tree", "clean", "dirty", 0},
		{"change-head", "clean", "clean", 0},
		{"fail", "clean", "clean", 1},
		{"outside", "none", "none", 0},
		{"missing-git", "none", "none", 0},
		{"unborn", "unknown", "unknown", 0},
		{"status-failure", "unknown", "unknown", 0},
	} {
		t.Run(test.mode, func(t *testing.T) {
			dir, head := gateRevisionProject(t, test.mode)
			if test.mode == "missing-git" {
				t.Setenv("PATH", t.TempDir())
			}
			var out bytes.Buffer
			code, err := gateCommand(context.Background(), dir, &out)
			if code != test.code || (err != nil) != (test.code != 0) {
				t.Fatalf("gate: code=%d err=%v output=%s", code, err, out.String())
			}
			lastHead := head
			if test.mode == "change-head" {
				lastHead = gateGit(t, dir, "rev-parse", "HEAD")
				if lastHead == head {
					t.Fatal("gate command did not move HEAD")
				}
			}
			lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
			first, last := "revision: "+test.first, "revision: "+test.last
			if test.first == "clean" || test.first == "dirty" {
				first = "revision: " + head + " " + test.first
				last = "revision: " + lastHead + " " + test.last
			}
			if len(lines) < 3 || lines[0] != first || lines[len(lines)-1] != last || strings.Count(out.String(), "revision: ") != 2 {
				t.Fatalf("want first=%q last=%q; output=%q", first, last, out.String())
			}
		})
	}
}

func gateRevisionProject(t *testing.T, mode string) (string, string) {
	dir := t.TempDir()
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	commands := [][]string{{binary, "-test.run=^TestGateCommandProcess$", "--", "gate-command-child", mode}}
	if mode == "change-head" {
		commands = [][]string{{"git", "-c", "core.hooksPath=" + filepath.Join(dir, "empty-hooks"), "-c", "commit.gpgsign=false", "-c", "user.name=Test", "-c", "user.email=test@local", "commit", "--allow-empty", "-m", "gate change"}}
	}
	data, err := json.Marshal(config.Gate{Commands: commands, Timeout: config.Duration(3 * time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, "theora.gate.json"), string(data))
	if mode == "outside" {
		// A gitfile blocks discovery of a checkout containing the test temp root.
		if err := os.Mkdir(filepath.Join(dir, "not-repo"), 0700); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, filepath.Join(dir, ".git"), "gitdir: not-repo\n")
	}
	if mode == "outside" || mode == "missing-git" {
		return dir, ""
	}
	gateGit(t, dir, "init", "-b", "main")
	if mode == "unborn" {
		return dir, ""
	}
	writeTestFile(t, filepath.Join(dir, "source.txt"), "initial\n")
	gateGit(t, dir, "add", ".")
	gateGit(t, dir, "-c", "user.name=Test", "-c", "user.email=test@local", "commit", "-m", "initial")
	head := gateGit(t, dir, "rev-parse", "HEAD")
	if len(head) != 40 {
		t.Fatalf("unexpected HEAD: %q", head)
	}
	switch mode {
	case "tracked":
		writeTestFile(t, filepath.Join(dir, "source.txt"), "edited\n")
	case "untracked", "hidden-untracked":
		writeTestFile(t, filepath.Join(dir, "new-source.txt"), "untracked\n")
		if mode == "hidden-untracked" {
			gateGit(t, dir, "config", "status.showUntrackedFiles", "no")
		}
	case "status-failure":
		gateGit(t, dir, "config", "status.relativePaths", "not-a-boolean")
	}
	return dir, head
}

func gateGit(t *testing.T, dir string, args ...string) string {
	argv := append([]string{"-c", "core.hooksPath=" + filepath.Join(dir, "empty-hooks"), "-c", "commit.gpgsign=false"}, args...)
	cmd := exec.Command("git", argv...)
	cmd.Dir = dir
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if !strings.HasPrefix(strings.ToUpper(key), "GIT_") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	data, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %q: %v %s", args, err, data)
	}
	return strings.TrimSpace(string(data))
}

func assertGateCommandOutput(t *testing.T, mode, dir string, commands [][]string, wantExit int, out, stderr string) {
	if !strings.Contains(out, fmt.Sprintf("argv: %q", commands[0])) || !strings.Contains(out, fmt.Sprintf("exit code: %d", wantExit)) {
		t.Fatalf("missing command result: %s", out)
	}
	if mode == "pass" || mode == "fail" {
		for _, text := range []string{"stdout payload; secret=\n", "stderr payload", "cwd=" + dir} {
			if !strings.Contains(out, text) {
				t.Errorf("output lacks %q: %s", text, out)
			}
		}
	}
	if strings.Contains(out, "must-not-leak") {
		t.Fatal("gate leaked a non-allowlisted environment variable")
	}
	if mode != "pass" {
		if strings.Contains(out, "second-command") {
			t.Fatal("gate did not stop on first failure")
		}
		return
	}
	if stderr != "" || !strings.Contains(out, fmt.Sprintf("argv: %q", commands[1])) {
		t.Fatalf("did not run all commands: %s %s", out, stderr)
	}
	if code, _, stderr := invoke(t, dir, "gate"); code != 0 || stderr != "" {
		t.Fatalf("cwd gate: %d %s", code, stderr)
	}
}

func assertDraftGate(t *testing.T, dir, out string, commands [][]string) {
	data, err := os.ReadFile(filepath.Join(dir, "theora.gate.json"))
	if commands == nil {
		if !os.IsNotExist(err) || !strings.Contains(out, "gate: 없음") {
			t.Fatalf("unexpected draft: %q %v out=%q", data, err, out)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	definition, err := config.ParseGate(data)
	if err != nil || !reflect.DeepEqual(definition.Commands, commands) || definition.Timeout != config.Duration(30*time.Minute) {
		t.Fatalf("draft: %+v %v", definition, err)
	}
	if !strings.Contains(out, "+ theora.gate.json") || !strings.Contains(out, "gate: 초안") {
		t.Fatalf("missing draft or guidance: %q", out)
	}
}

func TestProjectAddDraftsGateFile(t *testing.T) {
	t.Parallel()
	goCommands := [][]string{{"go", "build", "./..."}, {"go", "vet", "./..."}, {"go", "test", "./...", "-count=1"}}
	for _, test := range []struct {
		name     string
		files    map[string]string
		commands [][]string
	}{
		{"go", map[string]string{"go.mod": "module example.org/test"}, goCommands},
		{"rust", map[string]string{"Cargo.toml": "[package]"}, [][]string{{"cargo", "build"}, {"cargo", "test"}}},
		{"npm-test", map[string]string{"package.json": `{"scripts":{"test":"node test.js"}}`}, [][]string{{"npm", "test"}}},
		{"npm-no-test", map[string]string{"package.json": `{"scripts":{"build":"node build.js"}}`}, nil},
		{"python", map[string]string{"pyproject.toml": "[project]"}, [][]string{{"pytest"}}},
		{"none", nil, nil},
		{"existing", map[string]string{"go.mod": "module example.org/test", "theora.gate.json": "keep exactly, even if invalid\n"}, nil},
		{"priority", map[string]string{"go.mod": "module example.org/test", "Cargo.toml": "[package]", "package.json": `{"scripts":{"test":"test"}}`, "pyproject.toml": "[project]"}, goCommands},
		{"npm-no-test-python", map[string]string{"package.json": `{}`, "pyproject.toml": "[project]"}, [][]string{{"pytest"}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := outsideRepoDir(t)
			for name, content := range test.files {
				writeTestFile(t, filepath.Join(dir, name), content)
			}
			code, out, stderr := invoke(t, t.TempDir(), "project", "add", dir)
			if code != 0 || stderr != "" {
				t.Fatalf("init: %d %s", code, stderr)
			}
			if before, ok := test.files["theora.gate.json"]; ok {
				data, err := os.ReadFile(filepath.Join(dir, "theora.gate.json"))
				if err != nil || string(data) != before || !strings.Contains(out, "theora.gate.json (kept)") {
					t.Fatalf("changed existing gate: %q %v out=%q", data, err, out)
				}
				return
			}
			assertDraftGate(t, dir, out, test.commands)
		})
	}
}
