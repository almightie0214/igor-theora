package main

import (
	"encoding/json"
	"fmt"
	"os"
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
			timeout := config.Duration(30 * time.Minute)
			switch mode {
			case "fail":
				wantCode, wantExit = 1, 7
			case "missing", "invalid":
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
			assertGateCommandOutput(t, mode, dir, commands, wantExit, out, stderr)
		})
	}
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
		if !os.IsNotExist(err) || out != "" {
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
	if !strings.Contains(out, string(data)) || !strings.Contains(out, "확인 후 커밋하라") {
		t.Fatalf("missing draft or guidance: %q", out)
	}
}

func TestInitDraftsGateFile(t *testing.T) {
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
			dir := t.TempDir()
			for name, content := range test.files {
				writeTestFile(t, filepath.Join(dir, name), content)
			}
			code, out, stderr := invoke(t, t.TempDir(), "init", "--project", dir)
			if code != 0 || stderr != "" {
				t.Fatalf("init: %d %s", code, stderr)
			}
			if before, ok := test.files["theora.gate.json"]; ok {
				data, err := os.ReadFile(filepath.Join(dir, "theora.gate.json"))
				if err != nil || string(data) != before || out != "" {
					t.Fatalf("changed existing gate: %q %v out=%q", data, err, out)
				}
				return
			}
			assertDraftGate(t, dir, out, test.commands)
		})
	}
}
