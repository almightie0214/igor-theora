package engine

import (
	"context"
	"errors"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestRebuildSwitchIgnoresCurator(t *testing.T) {
	t.Parallel()
	f := newCurator(t)
	seedCurator(f, 20)
	entered := make(chan struct{})
	f.provider.set("t1/curator", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		close(entered)
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	checkCurator(t, f)
	awaitCuratorSignal(t, entered)
	runs := curateRuns(t, f)
	if len(runs) != 1 || runs[0].Status != "running" {
		t.Fatalf("curate not running: %+v", runs)
	}
	f.e.buildChecked = true
	f.e.switching = &buildReady{binary: "ready", head: f.base, since: f.clock.Now()}
	var restart *ErrRestartInto
	if err := f.e.Tick(f.ctx); !errors.As(err, &restart) || restart.Binary != "ready" {
		t.Fatalf("curator delayed switch: %v", err)
	}
	if err := f.e.stop(f.ctx); err != nil {
		t.Fatal(err)
	}
	// The replacement engine closes interrupted rows and starts with no notice.
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		f.tick()
	}
	runs = curateRuns(t, f)
	if len(runs) != 1 || runs[0].Status != "interrupted" || runs[0].Failure != graph.Interrupted || runs[0].FinishedAt.IsZero() {
		t.Fatalf("switch did not interrupt curate: %+v", runs)
	}
}
