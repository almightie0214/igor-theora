package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestRunFullOutputReadable(t *testing.T) {
	t.Parallel()
	s := Spec{Role: "implementer", Worktree: t.TempDir(), OutputDir: filepath.Join(t.TempDir(), "outputs"),
		RunAllow: [][]string{{os.Args[0], "-test.run=^TestFullOutputProcess$", "--"}}}
	out := invokeOutputRun(t, s, "lines")
	if len(out) > toolOutputLimit || !strings.Contains(out, `; full output: read_output "full-call"`) || !strings.HasSuffix(out, "[exit 0]") {
		t.Fatalf("len=%d tail=%q", len(out), out[max(0, len(out)-120):])
	}
	data, err := os.ReadFile(filepath.Join(s.OutputDir, "full-call.txt"))
	if err != nil || len(data) != 200<<10 {
		t.Fatalf("file bytes=%d err=%v", len(data), err)
	}
	for i, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		if line != fullOutputLine(i+1) {
			t.Fatalf("line %d changed: %q", i+1, line)
		}
	}
	s.ReadOutput = func(string) (string, error) {
		t.Fatal("file should take priority over events")
		return "", nil
	}
	s.Role = "reviewer"
	middle, denied := invokeTool(t, s, "read_output", map[string]any{"call_id": "full-call", "offset": 1024, "limit": 2})
	want := fmt.Sprintf("full-call: 2048 lines, showing 1024-1025\n1024: %s\n1025: %s\n", fullOutputLine(1024), fullOutputLine(1025))
	if denied || middle != want || strings.Contains(out, fullOutputLine(1024)) {
		t.Fatalf("middle=%q denied=%v", middle, denied)
	}
	checkFullOutputReadErrors(t, s)
	s.ReadOutput = func(id string) (string, error) { return "stored " + id + "\n", nil }
	fallback, _ := invokeTool(t, s, "read_output", map[string]any{"call_id": "absent"})
	if fallback != "absent: 1 lines, showing 1-1\n1: stored absent\n" {
		t.Fatalf("fallback=%q", fallback)
	}
	checkOutputDisabled(t, s)
}

func checkFullOutputReadErrors(t *testing.T, s Spec) {
	for _, args := range []map[string]any{
		{"call_id": "full-call", "offset": -1}, {"call_id": "full-call", "limit": 2001},
		{"call_id": "../outside"}, {"call_id": `..\outside`},
	} {
		result, _ := invokeTool(t, s, "read_output", args)
		if !strings.Contains(result, "tool_error:") {
			t.Fatalf("invalid args=%v result=%q", args, result)
		}
	}
}

func checkOutputDisabled(t *testing.T, s Spec) {
	s.Role, s.OutputDir = "implementer", ""
	without := invokeOutputRun(t, s, "lines")
	if strings.Contains(without, "full output:") {
		t.Fatal("empty OutputDir advertised a file")
	}
	entries, err := os.ReadDir(s.Worktree)
	if err != nil || len(entries) != 0 {
		t.Fatalf("empty OutputDir wrote files: %v %v", entries, err)
	}
}

func TestFullOutputWriteFailureWarnsOnce(t *testing.T) {
	t.Parallel()
	for _, child := range []string{"", "nested"} {
		t.Run("non-directory/"+child, func(t *testing.T) { checkOutputWriteFailure(t, child) })
	}
}

func checkOutputWriteFailure(t *testing.T, child string) {
	s := Spec{Role: "implementer", Worktree: t.TempDir(),
		RunAllow: [][]string{{os.Args[0], "-test.run=^TestFullOutputProcess$", "--"}}}
	want := invokeOutputRun(t, s, "lines")
	blockedPath := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(blockedPath, []byte("occupied"), 0600); err != nil {
		t.Fatal(err)
	}
	s.OutputDir = filepath.Join(blockedPath, child)
	var log bytes.Buffer
	s.Logger = slog.New(slog.NewJSONHandler(&log, nil))
	got := invokeOutputRun(t, s, "lines")
	if got != want || strings.Count(log.String(), `"level":"WARN"`) != 1 {
		t.Fatalf("output changed=%v log=%s", got != want, log.String())
	}
	calls := 0
	s.ReadOutput = func(id string) (string, error) {
		calls++
		if id != "full-call" {
			t.Fatalf("unexpected call_id=%q", id)
		}
		return got, nil
	}
	read, denied := invokeTool(t, s, "read_output", map[string]any{"call_id": "full-call", "limit": 1})
	expected, err := numberedText("full-call", got, 0, 1)
	if err != nil || denied || calls != 1 || read != expected {
		t.Fatalf("events fallback: denied=%v calls=%d output=%q err=%v", denied, calls, read, err)
	}
}

func TestFullOutputReadErrorDoesNotUseEvents(t *testing.T) {
	t.Parallel()
	s := Spec{Role: "implementer", OutputDir: t.TempDir(), ReadOutput: func(string) (string, error) {
		t.Fatal("existing invalid output must not silently use events")
		return "", nil
	}}
	if err := os.Mkdir(filepath.Join(s.OutputDir, "full-call.txt"), 0700); err != nil {
		t.Fatal(err)
	}
	out, denied := invokeTool(t, s, "read_output", map[string]any{"call_id": "full-call"})
	if denied || !strings.Contains(out, "tool_error: output must name a regular file") {
		t.Fatalf("output=%q denied=%v", out, denied)
	}
}

func TestFullOutputHonorsStreamCaps(t *testing.T) {
	t.Parallel()
	s := Spec{Role: "implementer", Worktree: t.TempDir(), OutputDir: t.TempDir(),
		RunAllow: [][]string{{os.Args[0], "-test.run=^TestFullOutputProcess$", "--"}}}
	out := invokeOutputRun(t, s, "cap")
	if len(out) > toolOutputLimit || !strings.Contains(out, "[truncated at least ") || !strings.Contains(out, `read_output "full-call"`) {
		t.Fatalf("output bytes=%d tail=%q", len(out), out[max(0, len(out)-120):])
	}
	data, err := os.ReadFile(filepath.Join(s.OutputDir, "full-call.txt"))
	want := strings.Repeat("o", 1<<20) + strings.Repeat("e", 1<<20)
	if err != nil || string(data) != want {
		t.Fatalf("file bytes=%d err=%v", len(data), err)
	}
}

func invokeOutputRun(t *testing.T, s Spec, mode string) string {
	argv := append(append([]string{}, s.RunAllow[0]...), mode)
	args, err := json.Marshal(map[string]any{"argv": argv})
	if err != nil {
		t.Fatal(err)
	}
	out, denied := executeTool(context.Background(), s, codex.Item{CallID: "full-call", Name: "run", Arguments: string(args)})
	if denied {
		t.Fatalf("run denied: %s", out)
	}
	return out
}

func fullOutputLine(i int) string { return fmt.Sprintf("%04d:%s", i, strings.Repeat("x", 94)) }

func TestFullOutputProcess(t *testing.T) {
	t.Parallel()
	for i, arg := range os.Args {
		if arg != "--" || i+1 >= len(os.Args) {
			continue
		}
		if os.Args[i+1] == "cap" {
			_, _ = os.Stdout.WriteString(strings.Repeat("o", 2<<20))
			_, _ = os.Stderr.WriteString(strings.Repeat("e", 2<<20))
			os.Exit(0)
		}
		for line := 1; line <= 2048; line++ {
			stream := os.Stdout
			if line > 1536 {
				stream = os.Stderr
			}
			fmt.Fprintln(stream, fullOutputLine(line))
		}
		os.Exit(0)
	}
}
