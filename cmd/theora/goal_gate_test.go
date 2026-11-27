package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func caseGoalAddGateRunnable(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	executable, err := os.Executable()
	designOK(t, err)
	missing := filepath.Join(t.TempDir(), "missing")
	commandGate := func(file string) string {
		return string(mustJSON(t, consoleRow{"commands": [][]string{{file}}}))
	}
	prepareRow := func(file string, outputs ...string) consoleRow {
		return consoleRow{"argv": []string{file}, "keys": []string{"lock"}, "outputs": outputs}
	}
	for _, tc := range []struct {
		name, gate, want string
		code             int
	}{
		{"absent", "", "", 0},
		{"missing name", commandGate("theora-missing-gate-cmd"), "theora-missing-gate-cmd", 2},
		{"absolute", commandGate(executable), "", 0},
		{"extensionless absolute", commandGate(strings.TrimSuffix(executable, ".exe")), "", 0},
		{"missing absolute", commandGate(missing), missing, 2},
		{"missing affected", string(mustJSON(t, consoleRow{"commands": [][]string{{executable}}, "affected": []string{"theora-missing-affected-cmd"}})), "theora-missing-affected-cmd", 2},
		{"multiple missing", string(mustJSON(t, consoleRow{"commands": [][]string{{"theora-missing-gate-cmd"}, {"theora-missing-gate-cmd"}}, "affected": []string{"theora-missing-affected-cmd"}})), "theora-missing-gate-cmd, theora-missing-affected-cmd", 2},
		{"relative", commandGate("./bin/tool"), "", 0},
		{"invalid definition", "{}", "gate.commands", 2},
		{"missing prepare", string(mustJSON(t, consoleRow{"prepare": []consoleRow{prepareRow("theora-missing-prep", "node_modules")}, "commands": [][]string{{executable}}})), "theora-missing-prep", 2},
		{"relative prepare", string(mustJSON(t, consoleRow{"prepare": []consoleRow{prepareRow("./scripts/setup", "node_modules")}, "commands": [][]string{{executable}}})), "", 0},
		{"absolute prepare", string(mustJSON(t, consoleRow{"prepare": []consoleRow{prepareRow(executable, "node_modules")}, "commands": [][]string{{executable}}})), "", 0},
		{"missing go runner", string(mustJSON(t, consoleRow{"tests": []consoleRow{{"runner": "go"}}})), "go", 2},
		{"missing vitest node runner", string(mustJSON(t, consoleRow{"tests": []consoleRow{{"runner": "vitest"}}})), "node", 2},
		{"missing node-test runner", string(mustJSON(t, consoleRow{"tests": []consoleRow{{"runner": "node-test"}}})), "node", 2},
		{"dedup node runners", string(mustJSON(t, consoleRow{"tests": []consoleRow{{"runner": "vitest"}, {"runner": "node-test"}}})), ": node (", 2},
		{"missing pytest runner", string(mustJSON(t, consoleRow{"tests": []consoleRow{{"runner": "pytest"}}})), "pytest", 2},
		{"pytest covered by root venv", string(mustJSON(t, consoleRow{"prepare": []consoleRow{prepareRow(executable, ".venv")}, "tests": []consoleRow{{"runner": "pytest"}}})), "", 0},
		{"pytest subdir covered by dir venv", string(mustJSON(t, consoleRow{"prepare": []consoleRow{prepareRow(executable, "backend/.venv")}, "tests": []consoleRow{{"runner": "pytest", "dir": "backend"}}})), "", 0},
		{"pytest subdir covered by root venv", string(mustJSON(t, consoleRow{"prepare": []consoleRow{prepareRow(executable, ".venv")}, "tests": []consoleRow{{"runner": "pytest", "dir": "backend"}}})), "", 0},
		{"pytest subdir uncovered by other venv", string(mustJSON(t, consoleRow{"prepare": []consoleRow{prepareRow(executable, "other/.venv")}, "tests": []consoleRow{{"runner": "pytest", "dir": "backend"}}})), "pytest", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runGoalAddGateCase(t, tc.gate, tc.want, tc.code)
		})
	}
	t.Run("pytest satisfied by python3 on PATH", func(t *testing.T) {
		binDir := t.TempDir()
		for _, name := range []string{"python3", "python3.exe"} {
			designOK(t, os.WriteFile(filepath.Join(binDir, name), []byte("#!/bin/sh\n"), 0755))
		}
		t.Setenv("PATH", binDir)
		runGoalAddGateCase(t, string(mustJSON(t, consoleRow{"tests": []consoleRow{{"runner": "pytest"}}})), "", 0)
	})
	t.Run("console goal add", func(t *testing.T) {
		dir, s, c, h := writeConsole(t)
		wakes := 0
		c.wakeEngine = func(string, string) { wakes++ }
		writeTestFile(t, filepath.Join(dir, "theora.gate.json"), commandGate("theora-missing-gate-cmd"))
		designStatus(t, consolePost(h, "/goal/add", issueSpec), 400, "theora-missing-gate-cmd")
		goals, err := s.Goals(context.Background())
		designOK(t, err)
		if len(goals) != 0 || wakes != 0 {
			t.Fatal("refused registration stored Goal or woke engine", goals, wakes)
		}
	})
}

func runGoalAddGateCase(t *testing.T, gateJSON, want string, wantCode int) {
	t.Helper()
	dir, s := projectStore(t)
	if gateJSON != "" {
		writeTestFile(t, filepath.Join(dir, "theora.gate.json"), gateJSON)
	}
	path := filepath.Join(dir, "goal.json")
	writeTestFile(t, path, issueSpec)
	code, _, stderr := invoke(t, dir, "goal", "add", path)
	if code == 2 {
		var entry struct {
			Error string `json:"error"`
		}
		designOK(t, json.Unmarshal([]byte(stderr), &entry))
		stderr = entry.Error
	}
	if code != wantCode || !strings.Contains(stderr, want) {
		t.Fatalf("goal add = %d %s; want %d with %q", code, stderr, wantCode, want)
	}
	if wantCode == 2 && !strings.Contains(stderr, "등록 전에 gate를 고친다") {
		t.Fatal("missing gate repair guidance", stderr)
	}
	goals, err := s.Goals(context.Background())
	designOK(t, err)
	wantCount := 0
	if wantCode == 0 {
		wantCount = 1
	}
	if len(goals) != wantCount {
		t.Fatalf("stored goals = %v; want count %d", goals, wantCount)
	}
}
