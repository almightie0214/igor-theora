package engine

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/gate"
)

func checkRebuildState(t *testing.T, f *fixture, stage, head string, at, deadline time.Time) *rebuildState {
	state := readState(t, f)
	if state.WriterPID != os.Getpid() {
		t.Fatalf("writer pid: %d; want %d", state.WriterPID, os.Getpid())
	}
	r := state.Rebuild
	if r == nil || r.Stage != stage || r.Head != head || !r.At.Equal(at) {
		t.Fatalf("build state: %+v; want %s %s at %s", r, stage, head, at)
	}
	if deadline.IsZero() {
		if r.Deadline != nil {
			t.Fatalf("unexpected deadline: %s", r.Deadline)
		}
	} else if r.Deadline == nil || !r.Deadline.Equal(deadline) {
		t.Fatalf("deadline: %v; want %s", r.Deadline, deadline)
	}
	if stage != "failed" && r.Error != "" {
		t.Fatalf("unexpected error: %q", r.Error)
	}
	return r
}

func TestRebuildStateStages(t *testing.T) {
	t.Parallel()
	t.Run("success and pending builds", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, oneTask(), nil)
		enableBuild(f)
		stagedBuild(f, "gate", 1, 0)
		f.e.switching = nil // The gate blocks switching once a real build is collected.
		f.tick()
		commitBuildFile(f, "core/change.go", "first\n")
		head := f.head()
		f.tick()
		checkRebuildState(t, f, "building", head, f.clock.Now(), time.Time{})
		awaitBuild(t, f.e.building)
		f.clock.advance(10 * time.Second)
		f.tick()
		deadline := f.clock.Now().Add(3 * time.Minute)
		checkRebuildState(t, f, "ready", head, f.clock.Now(), deadline)

		f.clock.advance(10 * time.Second)
		commitBuildFile(f, "core/change.go", "second\n")
		head = f.head()
		f.tick()
		checkRebuildState(t, f, "building", head, f.clock.Now(), time.Time{})
		awaitBuild(t, f.e.building)
		f.clock.advance(10 * time.Second)
		f.tick()
		checkRebuildState(t, f, "ready", head, f.clock.Now(), deadline)

		f.e.deps.BuildCommand = func(context.Context, string, []string, gate.Options) (gate.CommandResult, error) {
			return gate.CommandResult{}, errors.New("new head build failed")
		}
		f.clock.advance(10 * time.Second)
		commitBuildFile(f, "core/change.go", "third\n")
		f.tick()
		checkRebuildState(t, f, "building", f.head(), f.clock.Now(), time.Time{})
		awaitBuild(t, f.e.building)
		f.clock.advance(10 * time.Second)
		f.tick()
		checkRebuildState(t, f, "ready", head, f.clock.Now(), deadline)
		if f.e.switching.head != head {
			t.Fatal("failed build displaced ready binary")
		}
	})
	t.Run("failure without binary", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, oneTask(), nil)
		enableBuild(f)
		message := "compile\r\nfailed\t" + strings.Repeat("가", 220)
		f.e.deps.BuildCommand = func(context.Context, string, []string, gate.Options) (gate.CommandResult, error) {
			return gate.CommandResult{}, errors.New(message)
		}
		commitBuildFile(f, "core/change.go", "failed\n")
		if err := f.e.checkRebuild(f.ctx); err != nil {
			t.Fatal(err)
		}
		checkRebuildState(t, f, "building", f.head(), f.clock.Now(), time.Time{})
		awaitBuild(t, f.e.building)
		f.clock.advance(time.Second)
		if err := f.e.checkRebuild(f.ctx); err != nil {
			t.Fatal(err)
		}
		r := checkRebuildState(t, f, "failed", f.head(), f.clock.Now(), time.Time{})
		want := "compile failed " + strings.Repeat("가", 185)
		if r.Error != want || !utf8.ValidString(r.Error) || len([]rune(r.Error)) != 200 || strings.ContainsAny(r.Error, "\r\n") {
			t.Fatalf("failure text: %q", r.Error)
		}
		if f.e.switching != nil {
			t.Fatal("failed build entered switch wait")
		}
	})
	t.Run("no build", testRebuildStateAbsent)
}

func testRebuildStateAbsent(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"disabled", "unchanged", "docs", "skipped", "ancestor warning", "diff warning"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			f.deps.Revision = func() string { return f.base }
			switch mode {
			case "disabled":
				f.deps.Revision = func() string { return "" }
			case "docs":
				commitBuildFile(f, "docs/change.md", "docs\n")
			case "skipped":
				revision := f.commit(map[string]string{"core/change.go": "later\n"})
				f.deps.Revision = func() string { return revision }
				f.resetHead(f.base)
			case "ancestor warning", "diff warning":
				commitBuildFile(f, "core/change.go", "new\n")
				method := "IsAncestor"
				if mode == "diff warning" {
					method = "BuildChanged"
				}
				f.failNext(method, errors.New("query failed"))
			}
			f.e = New(f.deps)
			if err := f.e.checkRebuild(f.ctx); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(f.dir, ".theora", "data", "run.state"))
			var fields map[string]json.RawMessage
			if err != nil || json.Unmarshal(data, &fields) != nil {
				t.Fatalf("state: %s %v", data, err)
			}
			if _, exists := fields["rebuild"]; exists || f.e.building != nil {
				t.Fatalf("non-build wrote rebuild: %s", data)
			}
		})
	}
}
