package bridge

import (
	"context"
	"io"
	"path/filepath"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/bridgewire"
	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestFlowReopenDoesNotCountStaleSlotsAsCapacity(t *testing.T) {
	config := resolvedTestConfig(t, t.TempDir())
	prepareExcessFlowOwnership(t, config)
	input, writer := io.Pipe()
	defer writer.Close()
	output := newLockedBuffer()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := Run(ctx, config, newTestLogger(io.Discard), input, output)
	if err != nil {
		t.Fatal(err)
	}
	ready := false
	for _, event := range decodeAllEvents(t, output.Bytes()) {
		if event.Type == bridgewire.EventReady {
			ready = true
		}
	}
	if !ready {
		t.Fatal("stale slots prevented runtime readiness")
	}
	lease, err := acquireRuntimeLease(config.DataDir)
	if err != nil {
		t.Fatalf("failed initialization leaked lock: %v", err)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
}

// Create incompatible outstanding ownership through commands, not Flow SQL.
func prepareExcessFlowOwnership(t *testing.T, config Config) {
	t.Helper()
	ctx := context.Background()
	lease, err := acquireRuntimeLease(config.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	db, err := openDatabase(ctx, filepath.Join(config.DataDir, "bridge.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := prepareOwnerStorage(ctx, db); err != nil {
		t.Fatal(err)
	}
	r, err := flow.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Shutdown()
	if err := r.Initialize(ctx, flow.RuntimePolicy{}); err != nil {
		t.Fatal(err)
	}
	b := harnessBundle()
	b.Edges = nil
	if _, err := r.Publish(ctx, flow.PublishCommand{Project: b.Project, CommandID: "publish", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	approveFlowFixture(t, r, b.Project)
	harnessClaim(t, r, "first-slot")
	harnessClaim(t, r, "second-slot")
}
