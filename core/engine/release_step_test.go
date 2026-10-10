package engine

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestReleaseRecordsSteps(t *testing.T) {
	t.Parallel()
	t.Run("pass", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, oneTask(), nil)
		prepareRelease(f)
		enableRelease(f)
		assertReleaseSteps(t, f, waitRelease(f, 1), "push", "gate", "pr", "review", "comment", "merge")
	})
	t.Run("changes_requested", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, oneTask(), nil)
		prepareRelease(f)
		enableRelease(f)
		f.provider.set("/reviewer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
			return rejectReview(), nil
		})
		f.done()
		assertReleaseSteps(t, f, waitRelease(f, 1), "push", "gate", "pr", "review", "comment")
	})
	t.Run("gate_failed", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, oneTask(), nil)
		f.done()
		enableRelease(f)
		f.setGate(childArgs("fail"))
		f.e = New(f.deps)
		assertReleaseSteps(t, f, waitRelease(f, 1), "push", "gate", "pr", "comment")
	})
	t.Run("nothing_to_release", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, oneTask(), nil)
		f.done()
		enableRelease(f)
		f.gitCmd("push", "origin", "refs/heads/goal/g1:release")
		f.e = New(f.deps)
		run := waitRelease(f, 1)
		if !releaseValue(t, run).NothingToRelease {
			t.Fatal(run.Result)
		}
		assertReleaseSteps(t, f, run, "push")
	})
}

func assertReleaseSteps(t *testing.T, f *fixture, run store.Run, want ...string) {
	events, err := f.db.Events(f.ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, event := range events {
		if event.Kind != "note" {
			continue
		}
		var note struct {
			Step string `json:"release_step"`
		}
		if json.Unmarshal([]byte(event.Payload), &note) != nil || note.Step == "" {
			continue
		}
		got = append(got, note.Step)
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("release steps %v, want %v", got, want)
	}
}
