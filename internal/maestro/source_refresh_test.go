package maestro

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestSourceRefreshDecisions(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	for _, mode := range []string{"unchanged", "success", "failure"} {
		t.Run(mode, func(t *testing.T) {
			builds := 0
			head := "new"
			if mode == "unchanged" {
				head = "old"
			}
			s := &sourceRefresh{running: "old", revision: func(context.Context, string) (string, error) { return head, nil }, needsBuild: func(_ context.Context, _, a, b string) bool { return a != b }, build: func(context.Context, string, string) (string, error) {
				builds++
				if mode == "failure" {
					return "", errors.New("compile failure")
				}
				return "candidate", nil
			}}
			s.prepare(t.Context(), logger)
			s.prepare(t.Context(), logger)
			want := 1
			if mode == "unchanged" {
				want = 0
			}
			if builds != want {
				t.Fatalf("builds=%d want=%d", builds, want)
			}
			if s.running != "old" {
				t.Fatal("preparation changed live binary")
			}
			if mode == "success" && s.pending != "candidate" {
				t.Fatal("missing candidate")
			}
			if mode == "failure" && s.pending != "" {
				t.Fatal("failed candidate admitted")
			}
		})
	}
}

func TestSourceReplacementAndRollback(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := &sourceRefresh{running: "old", pending: "candidate", pendingRevision: "new", requested: true}
	c := Config{BridgeBin: "original"}
	if !s.advance(&c, nil, nil, logger) || c.BridgeBin != "candidate" {
		t.Fatal("replacement not selected")
	}
	if !s.advance(&c, nil, errors.New("health failure"), logger) || c.BridgeBin != "original" || s.running != "old" {
		t.Fatal("previous binary not restored")
	}
	if s.advance(&c, nil, errors.New("failure"), logger) {
		t.Fatal("rollback loop")
	}
	s = &sourceRefresh{running: "new", previous: "original"}
	now := time.Now()
	child := &childRecord{healthySince: now, lastHeartbeat: now.Add(stableWindow)}
	if s.advance(&c, child, errors.New("later crash"), logger) {
		t.Fatal("healthy replacement rolled back")
	}
}

func TestSourceBuildMatchesMain(t *testing.T) {
	root, head := sourceBuildFixture(t)
	path, err := buildSource(t.Context(), root, head)
	if err != nil {
		t.Fatal(err)
	}
	revision, err := binaryRevision(path)
	if err != nil || revision != head {
		t.Fatal(revision, err)
	}
	if sourceNeedsBuild(t.Context(), root, head, head) {
		t.Fatal("unchanged rebuilt")
	}
	writeSourceFixture(t, root, "cmd/bridge/main.go", "invalid go source")
	if _, err := sourceRevision(t.Context(), root); err == nil {
		t.Fatal("dirty source accepted")
	}
	commitSourceFixture(t, root)
	broken, err := sourceRevision(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	if !sourceNeedsBuild(t.Context(), root, head, broken) {
		t.Fatal("source change ignored")
	}
	if _, err = buildSource(t.Context(), root, broken); err == nil {
		t.Fatal("broken build accepted")
	}
	if after, err := binaryRevision(path); err != nil || after != head {
		t.Fatal("build failure changed original", after, err)
	}
}

func runSourceFixture(t *testing.T, root, name string, args ...string) {
	t.Helper()
	command := exec.Command(name, args...)
	command.Dir = root
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("%s %v: %v: %s", name, args, err, output)
	}
}
func writeSourceFixture(t *testing.T, root, path, content string) {
	t.Helper()
	target := filepath.Join(root, path)
	if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}
func commitSourceFixture(t *testing.T, root string) {
	t.Helper()
	runSourceFixture(t, root, "git", "add", ".")
	runSourceFixture(t, root, "git", "commit", "-m", "fixture")
}

func TestSourceRefreshRealBridgeHandoff(t *testing.T) {
	binary := buildRealBridge(t)
	output := newSafeBuffer()
	refresh := &sourceRefresh{running: "old", pending: binary, pendingRevision: "new", interval: 20 * time.Millisecond, revision: func(context.Context, string) (string, error) { return "new", nil }, needsBuild: func(context.Context, string, string, string) bool { return false }}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	dependencies := defaultSupervisorDependencies()
	var prior *childRecord
	dependencies.start = func(c Config, g uint64, id string) (*childRecord, error) {
		if prior != nil && prior.command.ProcessState == nil {
			t.Error("replacement before exact Wait")
		}
		child, err := startChild(c, g, id)
		if err == nil {
			prior = child
		}
		return child, err
	}
	go func() {
		result <- runSupervisor(ctx, Config{BridgeBin: binary, DataDir: t.TempDir(), refresh: refresh}, testLogger(output), NewStderrSink(output), defaultSupervisorSettings(), dependencies)
	}()
	waitForGenerationEvent(t, output, 2, "bridge_heartbeat")
	cancel()
	if err := awaitRunResult(t, result); err != nil {
		t.Fatal(err)
	}
	records := decodeLogLines(t, output.Bytes())
	findLogEvent(t, records, "bridge_source_replace")
	if prior == nil || prior.command.ProcessState == nil {
		t.Fatal("replacement child not joined")
	}
}

func TestSourceRefreshIncludesEmbeddedUIInputs(t *testing.T) {
	root, head := sourceBuildFixture(t)
	writeSourceFixture(t, root, "README.md", "documentation only")
	commitSourceFixture(t, root)
	docs, err := sourceRevision(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	if sourceNeedsBuild(t.Context(), root, head, docs) {
		t.Fatal("documentation rebuilt")
	}
	writeSourceFixture(t, root, "web/main.js", "console.log('updated UI')")
	commitSourceFixture(t, root)
	ui, err := sourceRevision(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	if !sourceNeedsBuild(t.Context(), root, docs, ui) {
		t.Fatal("embedded UI change ignored")
	}

}

func sourceBuildFixture(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	runSourceFixture(t, root, "git", "init", "-b", "main")
	runSourceFixture(t, root, "git", "config", "user.name", "fixture")
	runSourceFixture(t, root, "git", "config", "user.email", "fixture@example.invalid")
	writeSourceFixture(t, root, "go.mod", "module fixture\n\ngo 1.24\n")
	writeSourceFixture(t, root, ".gitignore", ".theora/\n")
	writeSourceFixture(t, root, "cmd/bridge/main.go", "package main\nfunc main() {}\n")
	commitSourceFixture(t, root)
	head, err := sourceRevision(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	return root, head
}
