package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestStatusRunStateAndParentRevision(t *testing.T) {
	t.Parallel()
	dir := gitProject(t)
	s, err := store.Open(filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	seedTask(t, s)
	path := filepath.Join(dir, ".theora", "data", "run.state")
	writeTestFile(t, path, `{"binary_revision":"child","writer_pid":1234,"rebuild":{"stage":"building","head":"next"},"auth_paused":null,"touch_waits": { },"empty_list": [ ],"push_failed":{"count":2},"last_restart":{"reason":"switched"},"parent":{"restarts":3,"last_exit":1}}`)
	var out bytes.Buffer
	if err := statusOutput(context.Background(), s, nil, &out, dir); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for _, part := range []string{"엔진: 꺼짐 · 마지막 바이너리 child", "MAESTRO", `push_failed: {"count":2}`, `last_restart: {"reason":"switched"}`} {
		if !strings.Contains(text, part) {
			t.Errorf("missing %s in %s", part, text)
		}
	}
	for _, hidden := range []string{"auth_paused:", "binary_revision:", "parent:", "rebuild:", "writer_pid:", "touch_waits:", "empty_list:", "부모 바이너리 revision ≠ head"} {
		if strings.Contains(text, hidden) {
			t.Fatal(text)
		}
	}
	server := httptest.NewServer(uiHandler(s, dir, "127.0.0.1:7470", testWakeAddress(t)))
	defer server.Close()
	checkUIResponse(t, server, "GET", "/status", 200, "엔진: 꺼짐 · 마지막 바이너리 child")
	writeTestFile(t, path, `{"auth_paused":null,"writer_pid":1234,"rebuild":{"stage":"ready"}}`)
	out.Reset()
	if err := statusOutput(context.Background(), s, nil, &out, dir); err != nil || strings.Contains(out.String(), "MAESTRO") {
		t.Fatalf("empty: %s %v", &out, err)
	}
	writeTestFile(t, path, `bad json`)
	if err := statusOutput(context.Background(), s, nil, io.Discard, dir); err == nil {
		t.Fatal("bad state accepted")
	}
}

func TestParentStateKeepsWriter(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, ".theora", "data", "run.state")
	writeTestFile(t, path, `{"writer_pid":1234,"binary_revision":"child","rebuild":{"stage":"ready","head":"next"}}`)
	before, err := readRunState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeParentState(dir, parentState{Restarts: 2, LastExit: 3}); err != nil {
		t.Fatal(err)
	}
	after, err := readRunState(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"writer_pid", "binary_revision", "rebuild"} {
		if !bytes.Equal(after[key], before[key]) {
			t.Fatalf("parent changed %s: %s", key, after[key])
		}
	}
}

func TestStatusEngineLine(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, path, want string }{
		{"equal", "", " = main"},
		{"core", "core/x.go", "main보다 1 commit 뒤, 빌드 대상 변경 있음"},
		{"docs", "docs/x.md", "main보다 1 commit 뒤, 빌드 대상 변경 없음"},
		{"parent", "cmd/theora/parent.go", "코드 바뀜 → run 재시작 필요"},
		{"parent-test", "cmd/theora/parent_test.go", " = main"},
		{"diverged", "", "main의 조상이 아님"},
		{"missing", "", "바이너리 기록 없음"},
		{"off", "", "엔진: 꺼짐 · 마지막 바이너리 "},
		{"bad-revision", "", "main 비교 실패:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := gitProject(t)
			ctx := context.Background()
			data, err := consoleGitMetadata(ctx, dir, "rev-parse", "main")
			if err != nil {
				t.Fatal(err)
			}
			revision := strings.TrimSpace(string(data))
			parent, pid := revision, os.Getpid()
			if tc.name == "diverged" {
				revision = statusDivergentRevision(t, dir)
				parent = revision // A divergent parent must not request a restart either.
			}
			if tc.path != "" {
				statusCommit(t, dir, tc.path)
			}
			if strings.HasPrefix(tc.name, "parent") {
				data, err = consoleGitMetadata(ctx, dir, "rev-parse", "main")
				if err != nil {
					t.Fatal(err)
				}
				revision = strings.TrimSpace(string(data)) // Child is current; parent is still old.
			}
			switch tc.name {
			case "missing":
				revision = ""
			case "off":
				pid = 0
			case "bad-revision":
				revision = strings.Repeat("0", 40)
			}
			writeTestFile(t, filepath.Join(dir, ".theora", "data", "run.state"), fmt.Sprintf(`{"binary_revision":%q,"parent":{"pid":%d,"binary_revision":%q}}`, revision, pid, parent))
			line := engineLine(ctx, dir)
			if !strings.Contains(line, tc.want) || strings.Contains(line, "\n") {
				t.Fatalf("%s: %s; want %s", tc.name, line, tc.want)
			}
			checkStatusEngineWording(t, tc.name, revision, line)
		})
	}
}

func checkStatusEngineWording(t *testing.T, name, revision, line string) {
	if name != "off" && !strings.HasPrefix(line, "엔진: 켜짐") {
		t.Fatal(line)
	}
	if name != "parent" && (strings.Contains(line, "재빌드") || strings.Contains(line, "재시작")) {
		t.Fatal("unwarranted action:", line)
	}
	if name == "equal" && line != "엔진: 켜짐 · 바이너리 "+revision[:12]+" = main" {
		t.Fatal(line)
	}
}

func statusDivergentRevision(t *testing.T, dir string) string {
	gitTest(t, dir, "switch", "-c", "other")
	statusCommit(t, dir, "docs/other.md")
	data, err := consoleGitMetadata(context.Background(), dir, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	gitTest(t, dir, "switch", "main")
	return strings.TrimSpace(string(data))
}

func statusCommit(t *testing.T, dir, path string) {
	writeTestFile(t, filepath.Join(dir, path), "changed\n")
	gitTest(t, dir, "add", path)
	gitTest(t, dir, "-c", "user.name=Test", "-c", "user.email=test@local", "commit", "-m", "Change "+path)
}

func TestStatusEngineUsesProjectGit(t *testing.T) {
	dir, other := gitProject(t), gitProject(t)
	data, err := consoleGitMetadata(context.Background(), dir, "rev-parse", "main")
	if err != nil {
		t.Fatal(err)
	}
	revision := strings.TrimSpace(string(data))
	statusCommit(t, dir, "core/x.go")
	writeTestFile(t, filepath.Join(dir, ".theora", "data", "run.state"), fmt.Sprintf(`{"binary_revision":%q,"parent":{"pid":%d,"binary_revision":%q}}`, revision, os.Getpid(), revision))
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	t.Setenv("GIT_WORK_TREE", other)
	line := engineLine(context.Background(), dir)
	if !strings.Contains(line, "main보다 1 commit 뒤, 빌드 대상 변경 있음") {
		t.Fatal(line)
	}
}

func TestStatusEngineComparisonFailure(t *testing.T) {
	t.Parallel()
	dir := gitProject(t)
	writeTestFile(t, filepath.Join(dir, ".theora", "data", "run.state"), fmt.Sprintf(`{"binary_revision":%q,"parent":{"pid":%d}}`, strings.Repeat("0", 40), os.Getpid()))
	code, text, stderr := invoke(t, dir, "status")
	if code != 0 || stderr != "" || !strings.Contains(text, "main 비교 실패:") {
		t.Fatalf("comparison failed status: %d %s %s", code, text, stderr)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if line := engineLine(ctx, dir); !strings.Contains(line, "main 비교 실패:") {
		t.Fatal(line)
	}
}

func TestChildEngineKeepsParentObservation(t *testing.T) {
	t.Parallel()
	dir := gitProject(t)
	cfg, deps := parentMaestroDeps(t, dir, tellScript(nil))
	parent := parentState{Restarts: 2, LastExit: 3, Revision: "parent"}
	if err := writeParentState(dir, parent); err != nil {
		t.Fatal(err)
	}
	state, err := readRunState(dir)
	if err != nil {
		t.Fatal(err)
	}
	deps.ParentState = state["parent"]
	// A failed single query exercises engine's state writer without an engine loop.
	deps.Provider = tellScript(func(context.Context, codex.Request) (codex.Response, error) {
		return codex.Response{}, codex.ErrProviderUnavailable
	})
	err = engine.MaestroOnce(context.Background(), deps, engine.Trigger{Task: graph.TaskRef{GoalID: "g", ID: "t"}})
	if err == nil {
		t.Fatal("expected provider failure")
	}
	state, err = readRunState(cfg.Project.Path)
	var got parentState
	if err != nil || json.Unmarshal(state["parent"], &got) != nil || got != parent {
		t.Fatalf("parent lost: %v %v", state, err)
	}
}
