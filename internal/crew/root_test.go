package crew

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestRootShutdownAdmissionAndBorrowedDatabase(t *testing.T) {
	ctx := context.Background()
	db, _ := openTestStore(t, filepath.Join(t.TempDir(), "root.sqlite"))
	root, err := Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	command := snapshotFixture(t)
	revision, err := root.Publish(ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	if queried, err := root.Query(ctx, command.Project, revision.Revision); err != nil || queried.Digest != revision.Digest {
		t.Fatalf("query: %v", err)
	}
	copy := root
	root.Shutdown()
	root.Shutdown()
	for _, inactive := range []Root{New(), {}, root, copy} {
		if _, err := inactive.Publish(ctx, command); !errors.Is(err, ErrRuntimeUnavailable) {
			t.Fatalf("publish admission: %v", err)
		}
		if _, err := inactive.Query(ctx, command.Project, revision.Revision); !errors.Is(err, ErrRuntimeUnavailable) {
			t.Fatalf("query admission: %v", err)
		}
		if _, err := inactive.Resolve(ctx, ResolveRequest{Project: command.Project, Revision: revision.Revision}); !errors.Is(err, ErrRuntimeUnavailable) {
			t.Fatalf("resolve admission: %v", err)
		}
		inactive.Shutdown()
	}
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("Crew closed borrowed database: %v", err)
	}
	if _, err := Open(ctx, nil); err == nil {
		t.Fatal("accepted nil database")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := Open(cancelled, db); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled open: %v", err)
	}
}
