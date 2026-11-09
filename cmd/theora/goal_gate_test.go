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
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, s := projectStore(t)
			if tc.gate != "" {
				writeTestFile(t, filepath.Join(dir, "theora.gate.json"), tc.gate)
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
			if code != tc.code || !strings.Contains(stderr, tc.want) {
				t.Fatalf("goal add = %d %s; want %d with %q", code, stderr, tc.code, tc.want)
			}
			if tc.code == 2 && !strings.Contains(stderr, "등록 전에 gate를 고친다") {
				t.Fatal("missing gate repair guidance", stderr)
			}
			goals, err := s.Goals(context.Background())
			designOK(t, err)
			wantCount := 0
			if tc.code == 0 {
				wantCount = 1
			}
			if len(goals) != wantCount {
				t.Fatalf("stored goals = %v; want count %d", goals, wantCount)
			}
		})
	}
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
