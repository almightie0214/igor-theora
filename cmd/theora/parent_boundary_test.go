package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestRunParentStopsOnConfigurationError(t *testing.T) {
	t.Parallel()
	binary := buildChild(t, `package main
import "os"
func main(){os.Exit(2)}`)
	dir := t.TempDir()
	opts := parentTestOptions(binary, io.Discard, io.Discard)
	code, err := runParent(context.Background(), config.Default(dir, ""), []string{"run", "--child"}, opts)
	if code != 2 || err == nil || len(opts.clock.(*parentClock).waits) != 0 {
		t.Fatalf("configuration error: %d %v", code, err)
	}
	state, err := readRunState(dir)
	if err != nil || !strings.Contains(string(state["parent"]), `"restarts":0,"last_exit":2`) {
		t.Fatalf("state: %s %v", state, err)
	}
}

func TestRunParentStopsRepeatedFailedReplacement(t *testing.T) {
	t.Parallel()
	dir, _ := projectStore(t) // Contract-0 automatic replacement keeps its old fallback.
	next := runtimeChild(t, dir, buildChild(t, `package main
import "os"
func main(){os.Exit(1)}`))
	path := filepath.Join(dir, ".theora", "runtime", "next")
	first := buildChild(t, fmt.Sprintf(`package main
import "os"
func main(){os.WriteFile(%q,[]byte(%q),0600);os.Exit(3)}`, path, next))
	var stderr bytes.Buffer
	opts := parentTestOptions(first, io.Discard, &stderr)
	opts.launch = launchChild
	code, err := superviseChildren(context.Background(), config.Default(dir, ""), []string{"run", "--child"}, opts)
	if code != 1 || err == nil || !strings.Contains(err.Error(), "already failed") || strings.Count(stderr.String(), "WARN") != 1 {
		t.Fatalf("repeat replacement: %d %v %s", code, err, &stderr)
	}
	if len(opts.clock.(*parentClock).waits) != 0 {
		t.Fatal("rollback/replacement should not wait or ask Maestro")
	}
}

func parentDirectoryLink(t *testing.T, target, link string) {
	if err := os.Symlink(target, link); err == nil {
		return
	}
	output, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput()
	if err != nil {
		t.Fatalf("create directory link: %s %v", output, err)
	}
}

func TestNextChildBinaryPathBoundary(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	runtimeDir := filepath.Join(dir, ".theora", "runtime")
	binary := filepath.Join(runtimeDir, "child.exe")
	writeTestFile(t, binary, "binary")
	outside := t.TempDir()
	external := filepath.Join(outside, "child.exe")
	writeTestFile(t, external, "outside")
	parentDirectoryLink(t, outside, filepath.Join(runtimeDir, "outside"))
	parentDirectoryLink(t, runtimeDir, filepath.Join(dir, "runtime-alias"))
	canonical, err := filepath.EvalSymlinks(binary)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, path string
		failed     map[string]bool
		want       bool
	}{
		{"valid", binary, nil, true},
		{"relative", "child.exe", nil, false},
		{"empty", "", nil, false},
		{"outside", external, nil, false},
		{"traversal", runtimeDir + string(os.PathSeparator) + ".." + string(os.PathSeparator) + ".." + string(os.PathSeparator) + "child.exe", nil, false},
		{"linked-outside", filepath.Join(runtimeDir, "outside", "child.exe"), nil, false},
		{"outside-alias", filepath.Join(dir, "runtime-alias", "child.exe"), nil, false},
		{"directory", runtimeDir, nil, false},
		{"missing", filepath.Join(runtimeDir, "missing.exe"), nil, false},
		{"failed", binary, map[string]bool{canonical: true}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeTestFile(t, filepath.Join(runtimeDir, "next"), tc.path)
			got, err := nextChildBinary(dir, tc.failed)
			if tc.want && (err != nil || got != canonical) || !tc.want && err == nil {
				t.Fatalf("path %q: %q %v", tc.path, got, err)
			}
		})
	}
}

func TestNextChildBinaryCanonicalRuntime(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, ".theora", "data", "marker"), "")
	target := t.TempDir()
	parentDirectoryLink(t, target, filepath.Join(dir, ".theora", "runtime"))
	binary := filepath.Join(dir, ".theora", "runtime", "child.exe")
	writeTestFile(t, binary, "binary")
	writeTestFile(t, filepath.Join(dir, ".theora", "runtime", "next"), binary)
	got, err := nextChildBinary(dir, nil)
	want, canonicalErr := filepath.EvalSymlinks(binary)
	if canonicalErr != nil {
		if err == nil {
			t.Fatal("accepted runtime link without resolving its target")
		}
		return
	}
	if err != nil || canonicalErr != nil || got != want {
		t.Fatalf("canonical runtime: %q %v want=%q %v", got, err, want, canonicalErr)
	}
}

func TestRunParentCancellationDuringMaestro(t *testing.T) {
	t.Parallel()
	binary := buildChild(t, `package main
import "os"
func main(){os.Exit(1)}`)
	for _, stage := range []string{"dependencies", "query"} {
		t.Run(stage, func(t *testing.T) {
			dir := t.TempDir()
			s, err := store.Open(filepath.Join(dir, "test.sqlite3"))
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			seedTask(t, s)
			seedRun(t, s, "implement", 1)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			closed, queries := 0, 0
			opts := parentTestOptions(binary, io.Discard, io.Discard)
			opts.deps = func(context.Context, config.Config, *slog.Logger) (engine.Deps, func() error, error) {
				if stage == "dependencies" {
					cancel()
					return engine.Deps{}, nil, context.Canceled
				}
				return engine.Deps{Store: s}, func() error { closed++; return nil }, nil
			}
			opts.once = func(ctx context.Context, _ engine.Deps, _ engine.Trigger) error {
				queries++
				cancel()
				return ctx.Err()
			}
			code, err := runParent(ctx, config.Default(dir, ""), []string{"run", "--child"}, opts)
			if code != 0 || err != nil || stage == "query" && (closed != 1 || queries != 1) {
				t.Fatalf("cancellation: %d %v closed=%d queries=%d", code, err, closed, queries)
			}
		})
	}
}

func TestParentFailuresOnlyCountsInvokedQueries(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s, err := store.Open(filepath.Join(dir, "empty.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	opts := parentTestOptions("", io.Discard, io.Discard)
	f := parentFailures{}
	closed, queries := 0, 0
	opts.deps = func(context.Context, config.Config, *slog.Logger) (engine.Deps, func() error, error) {
		return engine.Deps{}, nil, errors.New("dependencies unavailable")
	}
	if err := f.ask(context.Background(), config.Config{}, opts, ""); err == nil || len(f.queries) != 0 {
		t.Fatalf("dependency failure counted: %+v %v", f, err)
	}
	opts.deps = func(context.Context, config.Config, *slog.Logger) (engine.Deps, func() error, error) {
		return engine.Deps{Store: s}, func() error { closed++; return nil }, nil
	}
	if err := f.ask(context.Background(), config.Config{}, opts, ""); err == nil || len(f.queries) != 0 || closed != 1 {
		t.Fatalf("task failure counted: %+v closed=%d %v", f, closed, err)
	}
	seedTask(t, s)
	seedRun(t, s, "implement", 1)
	opts.once = func(context.Context, engine.Deps, engine.Trigger) error {
		queries++
		if len(f.queries) == 0 || !f.queries[len(f.queries)-1].Equal(opts.clock.Now()) {
			t.Errorf("query not recorded at invocation: %+v", f)
		}
		return errors.New("provider unavailable")
	}
	for range 2 {
		if err := f.ask(context.Background(), config.Config{}, opts, ""); err == nil {
			t.Fatal("missing provider error")
		}
	}
	if err := f.ask(context.Background(), config.Config{}, opts, ""); err == nil || queries != 2 || closed != 3 {
		t.Fatalf("hourly limit: queries=%d closed=%d %v", queries, closed, err)
	}
	opts.clock.(*parentClock).at = opts.clock.Now().Add(time.Hour)
	if err := f.ask(context.Background(), config.Config{}, opts, ""); err == nil || len(f.queries) != 1 || queries != 3 {
		t.Fatalf("expired query window: %+v calls=%d %v", f, queries, err)
	}
}

func TestRunChildRestartJoinedWithCleanupError(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	err := errors.Join(&engine.ErrRestartInto{Binary: "next.exe"}, errors.New("remove run lock"))
	code, err := runChild(context.Background(), dir, err)
	if code != 3 || err != nil {
		t.Fatalf("joined restart lost: %d %v", code, err)
	}
}
