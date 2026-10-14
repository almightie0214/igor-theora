package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func invoke(t *testing.T, dir string, args ...string) (int, string, string) {
	var out, stderr bytes.Buffer
	arg, _ := parseArguments(args, dir)
	wakeAt := "127.0.0.1:0"
	if arg.command != "run" {
		wakeAt = testWakeAddress(t)
	}
	// Run binds its own temporary port; writes dial a port owned by the test.
	code := executeWithIssues(context.Background(), args, dir, &out, &stderr, wakeAt, testIssues(), func(context.Context, string) error { return nil })
	return code, out.String(), stderr.String()
}

// Keep the temporary port bound for the test so another process cannot take it.
// These tests do not need an engine; a connection can safely queue and close.
func testWakeAddress(t *testing.T) string {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	return listener.Addr().String()
}

func TestProjectAddRefusesExisting(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	code, _, stderr := invoke(t, dir, "project", "add", dir)
	if code != 0 {
		t.Fatalf("init: %d %s", code, stderr)
	}
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(before, &fields); err != nil {
		t.Fatal(err)
	}
	if _, ok := fields["gate"]; ok {
		t.Fatal("init must not put gate in theora.json")
	}
	code, _, stderr = invoke(t, dir, "project", "add", dir, "--branch", "different")
	after, err := os.ReadFile(path)
	if code != 1 || !strings.Contains(stderr, "already exists") || err != nil || !bytes.Equal(before, after) {
		t.Fatalf("second init: %d %s; changed=%v, %v", code, stderr, !bytes.Equal(before, after), err)
	}
}

func TestArgumentsAndVersion(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{nil, {"unknown"}, {"run", "extra"}, {"ui", "extra"}, {"ui", "--branch", "main"}, {"ui", "--raw"}, {"ui", "--attempt", "1"}, {"ui", "--run", "1"}, {"status", "--raw"}, {"usage", "g", "extra"}, {"usage", "--branch", "main"}, {"usage", "--raw"}, {"usage", "--attempt", "1"}, {"usage", "--run", "1"}, {"log", "g/t", "--attempt", "0"}, {"init", "--project"}, {"gate", "extra"}, {"gate", "--branch", "main"}, {"gate", "--raw"}, {"gate", "--attempt", "1"}, {"gate", "--run", "1"}, {"gate", "--provider", "codex"}, {"gate", "--project"}, {"structurecheck"}, {"goal", "update"}, {"goal", "update", "goal.json", "extra"}, {"goal", "update", "goal.json", "--branch", "main"}, {"goal", "update", "goal.json", "--raw"}, {"goal", "update", "goal.json", "--provider", "codex"}} {
		code, _, stderr := invoke(t, t.TempDir(), args...)
		if code != 2 || stderr == "" {
			t.Fatalf("%q: %d %s", args, code, stderr)
		}
	}
	dir := t.TempDir()
	a, err := parseArguments([]string{"gate", "--project", "tree"}, dir)
	if err != nil || a.command != "gate" || a.project != filepath.Join(dir, "tree") {
		t.Fatalf("gate arguments: %+v %v", a, err)
	}
	t.Run("goal update", func(t *testing.T) {
		a, err := parseArguments([]string{"goal", "update", "goal.json", "--project", "tree"}, dir)
		if err != nil || a.command != "goal update" || a.project != filepath.Join(dir, "tree") || len(a.values) != 1 || a.values[0] != "goal.json" {
			t.Fatalf("goal update arguments: %+v %v", a, err)
		}
	})
	t.Run("goal close", func(t *testing.T) {
		a, err := parseArguments([]string{"goal", "close", "g", "replaced by g2", "--project", "tree"}, dir)
		if err != nil || a.command != "goal close" || a.project != filepath.Join(dir, "tree") || len(a.values) != 2 || a.values[0] != "g" || a.values[1] != "replaced by g2" {
			t.Fatalf("goal close arguments: %+v %v", a, err)
		}
		for _, args := range [][]string{
			{"goal", "close"}, {"goal", "close", "g"}, {"goal", "close", "g", "reason", "extra"},
			{"goal", "close", "g", "reason", "--raw"}, {"goal", "close", "g", "reason", "--branch", "main"},
			{"goal", "close", "g", "reason", "--provider", "codex"}, {"goal", "close", "g", "reason", "--attempt", "1"},
			{"goal", "close", "g", "reason", "--run", "1"},
		} {
			if _, err := parseArguments(args, dir); err == nil {
				t.Fatalf("accepted %q", args)
			}
		}
	})
	code, out, stderr := invoke(t, t.TempDir(), "version")
	if code != 0 || !strings.HasPrefix(out, "theora ") || stderr != "" {
		t.Fatalf("version: %d %q %q", code, out, stderr)
	}
}

func TestRunControlFlags(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{"run", "--start", "--until", "g/t"}, {"run", "--start=false", "--until", "g/t"},
		{"run", "--until"}, {"run", "--until="}, {"run", "--until", "g/"},
		{"status", "--start"}, {"start", "--until", "g/t"},
	} {
		if code, _, stderr := invoke(t, t.TempDir(), args...); code != 2 || stderr == "" {
			t.Fatal(args, code, stderr)
		}
	}
	for _, args := range [][]string{{"run", "--start"}, {"--start", "run"}, {"run", "--until", "g/t"}, {"run", "--until=g"}} {
		dir := t.TempDir()
		a, err := parseArguments(args, dir)
		if err != nil {
			t.Fatal(args, err)
		}
		child, err := parseArguments(a.childArgs, dir)
		if err != nil || !child.child || child.start != a.start || child.until != a.until {
			t.Fatal(args, child, err)
		}
	}
}

func TestLoginProviderFlag(t *testing.T) {
	t.Parallel()
	project, cwd := t.TempDir(), t.TempDir()
	if code, _, stderr := invoke(t, cwd, "project", "add", project); code != 0 {
		t.Fatalf("init: %d %s", code, stderr)
	}
	configDir := filepath.Join(project, ".theora", "config")
	for _, name := range []string{"codex", "claude"} {
		writeTestFile(t, filepath.Join(configDir, name+"-auth.json"), name+" credentials")
	}
	path := filepath.Join(configDir, "xai-auth.json")
	writeTestFile(t, path, `{"provider":"xai","access_token":"xai-access","refresh_token":"xai-refresh","expires_at":"2099-01-01T00:00:00Z"}`)
	t.Run("adds account", func(t *testing.T) {
		before := readFileString(t, path)
		if err := addAccount(context.Background(), "xai", project, loginWriter("xai", "added", "added@example.com")); err != nil {
			t.Fatal(err)
		}
		if readFileString(t, path) != before {
			t.Fatal("existing xai file changed")
		}
		if _, err := os.Stat(filepath.Join(configDir, "xai-auth-2.json")); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"codex", "claude"} {
			if readFileString(t, filepath.Join(configDir, name+"-auth.json")) != name+" credentials" {
				t.Fatalf("login changed %s", name)
			}
		}
	})
	t.Run("invalid flags", func(t *testing.T) {
		for _, args := range [][]string{{"login", "--provider", "nope"}, {"logout", "--provider", "nope"}, {"login", "--provider", ""}, {"run", "--provider", "xai"}} {
			if code, _, stderr := invoke(t, cwd, args...); code != 2 {
				t.Fatalf("%q: %d %s", args, code, stderr)
			}
		}
	})
	t.Run("logout only xai", func(t *testing.T) {
		code, _, stderr := invoke(t, cwd, "logout", "--provider", "xai", "--project", project)
		if code != 0 || stderr != "" {
			t.Fatalf("xai logout: %d %s", code, stderr)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("xai auth remains: %v", err)
		}
		for _, name := range []string{"codex", "claude"} {
			data, err := os.ReadFile(filepath.Join(configDir, name+"-auth.json"))
			if err != nil || string(data) != name+" credentials" {
				t.Fatalf("logout changed %s auth: %v", name, err)
			}
		}
	})
}

func TestProjectAddRejectsBlankFlags(t *testing.T) {
	t.Parallel()
	for _, flag := range []string{"--branch", "--project"} {
		for _, value := range []string{"", " \t\n"} {
			t.Run(flag+"="+value, func(t *testing.T) {
				dir := t.TempDir()
				args := []string{"project", "add", dir, flag, value}
				if flag == "--project" {
					args = []string{"project", "add", value}
				}
				code, _, stderr := invoke(t, dir, args...)
				if code != 2 || !strings.Contains(stderr, flag+" must not be blank") {
					t.Errorf("blank flag: %d %s", code, stderr)
				}
				if _, err := os.Stat(filepath.Join(dir, ".theora")); !os.IsNotExist(err) {
					t.Errorf("invalid arguments created project state: %v", err)
				}
			})
		}
	}
}
