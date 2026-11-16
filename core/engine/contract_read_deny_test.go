package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
)

func TestReadDeny(t *testing.T) {
	for _, role := range []string{"implementer", "lane", "reviewer", "advisor", "cause", "checker", "retro", "librarian", "curator"} {
		t.Run(role, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) { checkReadDenyRole(t, role) })
		})
	}
	t.Run("missing_home", func(t *testing.T) { synctest.Test(t, checkReadDenyMissingHome) })
}

func checkReadDenyRole(t *testing.T, role string) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	f := newFixture(t, oneTask(), nil)
	a := laneAttempt(t, f)
	dirs, err := config.SecretDirs()
	if err != nil {
		t.Fatal(err)
	}
	settings, err := config.SettingsDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(settings, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(settings, "readable.txt")
	if err := os.WriteFile(path, []byte("public settings marker"), 0600); err != nil {
		t.Fatal(err)
	}
	kind := role
	if kind == "lane" {
		kind = "implementer"
	}
	f.write(filepath.Join(".theora", "roles", kind, "agent.md"), strings.Repeat("Read the assigned file. ", 200))
	f.write(filepath.Join(".theora", "roles", kind, "tools.md"), "Use the provided tools.")
	spec := f.e.roleSpec(f.ctx, a, kind, f.e.settings())
	if role == "lane" {
		lane := &laneState{index: 1, runID: a.runID, paths: []string{"left.txt"}}
		spec = f.e.laneSpec(f.ctx, a, lane, laneInputs(), f.e.settings())
	}
	if !slices.Equal(spec.ReadDeny, dirs) || spec.OutsideReadOff {
		t.Fatalf("ReadDeny=%v OutsideReadOff=%v, want %v", spec.ReadDeny, spec.OutsideReadOff, dirs)
	}
	// curator exposes only submit_digest, not file tools.
	if role != "curator" {
		checkReadDenySettings(t, f, spec, path)
	}
}

func checkReadDenySettings(t *testing.T, f *fixture, spec agent.Spec, path string) {
	t.Helper()
	observed := false
	step := 0
	f.provider.set("t1/"+spec.Model, func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		step++
		if step == 1 {
			return response(toolCall("read_file", map[string]any{"path": path})), nil
		}
		observed = strings.Contains(laneRequestText(req), "public settings marker") && !strings.Contains(laneRequestText(req), "tool_denied:")
		return codex.Response{}, context.Canceled
	})
	spec.Sink = nil
	if spec.Role == "advisor" {
		spec.AdviceRequest = &agent.AdviceRequest{ID: 1, Kind: "question", Body: "Read settings"}
	}
	_, err := agent.Run(f.ctx, spec)
	if !errors.Is(err, context.Canceled) || !observed {
		t.Fatalf("settings read observed=%v, run error=%v", observed, err)
	}
}

func checkReadDenyMissingHome(t *testing.T) {
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")
	f := newFixture(t, oneTask(), nil)
	a := f.e.newAttempt(f.task("t1"), nil)
	spec := f.e.roleSpec(f.ctx, a, "implementer", f.e.settings())
	if !spec.OutsideReadOff || !strings.Contains(f.log.String(), `"level":"WARN"`) {
		t.Fatalf("missing home must disable outside reads and warn: off=%v log=%s", spec.OutsideReadOff, f.log.String())
	}
}
