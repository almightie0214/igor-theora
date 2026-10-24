package main

import (
	"bytes"
	"context"
	"net"
	"path/filepath"
	"strings"
	"testing"
)

func caseArgumentsAndVersion(t *testing.T) {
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

func caseRunControlFlags(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{"run", "--start", "--until", "g/t"}, {"run", "--start=false", "--until", "g/t"},
		{"run", "--until"}, {"run", "--until="}, {"run", "--until", "g/"}, {"run", "--binary", "manual.exe"},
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

func invoke(t *testing.T, dir string, args ...string) (int, string, string) {
	var out, stderr bytes.Buffer
	arg, _ := parseArguments(args, dir)
	wakeAt := "127.0.0.1:0"
	if arg.command != "run" {
		wakeAt = testWakeAddress(t)
	}

	code := executeWithIssues(context.Background(), args, dir, &out, &stderr, wakeAt, testIssues(), func(context.Context, string) error { return nil })
	return code, out.String(), stderr.String()
}

func testWakeAddress(t *testing.T) string {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	return listener.Addr().String()
}
