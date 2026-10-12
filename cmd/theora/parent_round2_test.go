package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
)

func TestRunParentAcceptsQuickReplacementChain(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	last := runtimeChild(t, dir, buildChild(t, `package main
import "fmt"
func main(){fmt.Print("last child")}`))
	final := filepath.Join(filepath.Dir(last), "final.exe")
	if err := os.Rename(last, final); err != nil {
		t.Fatal(err)
	}
	next := filepath.Join(dir, ".theora", "runtime", "next")
	second := runtimeChild(t, dir, buildChild(t, fmt.Sprintf(`package main
import "os"
func main(){os.WriteFile(%q,[]byte(%q),0600);os.Exit(3)}`, next, final)))
	first := buildChild(t, fmt.Sprintf(`package main
import "os"
func main(){os.WriteFile(%q,[]byte(%q),0600);os.Exit(3)}`, next, second))
	var out, stderr bytes.Buffer
	opts := parentTestOptions(first, &out, &stderr)
	code, err := runParent(context.Background(), config.Default(dir, ""), []string{"run", "--child"}, opts)
	if code != 0 || err != nil || out.String() != "last child" || strings.Contains(stderr.String(), "WARN") {
		t.Fatalf("quick replacements: %d %v stdout=%q stderr=%q", code, err, &out, &stderr)
	}
	state, err := readRunState(dir)
	if err != nil || !strings.Contains(string(state["parent"]), `"restarts":2,"last_exit":0`) || len(opts.clock.(*parentClock).waits) != 0 {
		t.Fatalf("replacement state: %s %v waits=%v", state, err, opts.clock.(*parentClock).waits)
	}
}

func TestParentQueryReadsObservedState(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	seedTask(t, s)
	seedRun(t, s, "implement", 1)
	state := `{"binary_revision":"child-revision","auth_paused":"credentials","push_failed":"push failed","parent":{"restarts":3,"last_exit":1}}`
	writeTestFile(t, filepath.Join(dir, ".theora", "data", "run.state"), state)
	opts := parentTestOptions("", io.Discard, io.Discard)
	closed, queries := 0, 0
	opts.deps = func(context.Context, config.Config, *slog.Logger) (engine.Deps, func() error, error) {
		return engine.Deps{Store: s}, func() error { closed++; return nil }, nil
	}
	opts.once = func(_ context.Context, deps engine.Deps, _ engine.Trigger) error {
		queries++
		var got map[string]json.RawMessage
		if err := json.Unmarshal(deps.ObservedState, &got); err != nil || string(got["binary_revision"]) != `"child-revision"` || string(got["auth_paused"]) != `"credentials"` || string(got["push_failed"]) != `"push failed"` {
			t.Errorf("parent observed state: %s %v", deps.ObservedState, err)
		}
		return &engine.ErrMaestroResult{Action: "restart"}
	}
	f := parentFailures{}
	if err := f.ask(context.Background(), config.Default(dir, ""), opts, ""); err != nil || closed != 1 || queries != 1 {
		t.Fatalf("query: %v closed=%d queries=%d", err, closed, queries)
	}
	writeTestFile(t, filepath.Join(dir, ".theora", "data", "run.state"), "invalid JSON")
	closeErr := errors.New("close store")
	opts.deps = func(context.Context, config.Config, *slog.Logger) (engine.Deps, func() error, error) {
		return engine.Deps{Store: s}, func() error { closed++; return closeErr }, nil
	}
	if err := f.ask(context.Background(), config.Default(dir, ""), opts, ""); !errors.Is(err, closeErr) || !strings.Contains(err.Error(), "invalid character") || closed != 2 || queries != 1 || len(f.queries) != 1 {
		t.Fatalf("invalid state cleanup: %v closed=%d queries=%d query history=%v", err, closed, queries, f.queries)
	}
}

func TestRunDependenciesKeepOnlyParentState(t *testing.T) {
	t.Parallel()
	dir := gitProject(t)
	cfg, err := config.Load(filepath.Join(dir, ".theora", "config", "theora.json"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Roles.Implementer.Provider, cfg.Roles.Reviewer.Provider, cfg.Roles.Maestro.Provider, cfg.Roles.Briefer.Provider, cfg.Roles.Designer.Provider = "xai", "xai", "xai", "xai", "xai"
	writeTestFile(t, filepath.Join(dir, ".theora", "config", "xai-auth.json"), `{"provider":"xai","access_token":"test","refresh_token":"test","expires_at":"2099-01-01T00:00:00Z"}`)
	writeTestFile(t, filepath.Join(dir, ".theora", "data", "run.state"), `{"binary_revision":"old-child","parent":{"restarts":3,"last_exit":1}}`)
	deps, closeDeps, err := localRunDeps(t, context.Background(), cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if err := closeDeps(); err != nil {
		t.Fatal(err)
	}
	if len(deps.ObservedState) != 0 || string(deps.ParentState) != `{"restarts":3,"last_exit":1}` {
		t.Fatalf("child dependencies: observed=%s parent=%s", deps.ObservedState, deps.ParentState)
	}
}
