package flow

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestPublishReceiptAndHistory(t *testing.T) {
	ctx := context.Background()
	path := storePath(t)
	db := fileDatabase(t, path)
	root, err := Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	b := validBundle()
	command := PublishCommand{Project: b.Project, CommandID: "publish", Bundle: b}
	first, err := root.Publish(ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	// Collection order and caller-supplied digests are not semantic content.
	command.Bundle = validBundle()
	nodes := command.Bundle.Tasks[0].Workflow.Units
	nodes[0], nodes[1] = nodes[1], nodes[0]
	command.Bundle.Graph.ContentDigest[0] = 99
	again, err := root.Publish(ctx, command)
	if err != nil || first != again {
		t.Fatalf("replay: %+v %v", again, err)
	}
	command.Bundle.Objective = "different"
	if _, err := root.Publish(ctx, command); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("conflict: %v", err)
	}
	command.Bundle.Tasks = nil
	if _, err := root.Publish(ctx, command); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("invalid conflicting replay: %v", err)
	}
	b.Graph.Revision = 2
	b.Tasks[0].Workflow.WorkflowRun = "exec-replacement"
	b.Objective = "replacement"
	replacement := PublishCommand{Project: b.Project, CommandID: "replace", ExpectedCurrentRevision: 1, Bundle: b}
	if _, err := root.Publish(ctx, replacement); err != nil {
		t.Fatal(err)
	}
	replacement.CommandID = "stale"
	if _, err := root.Publish(ctx, replacement); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("CAS: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	root, err = Open(ctx, fileDatabase(t, path))
	if err != nil {
		t.Fatal(err)
	}
	assertPublishedHistory(t, root, first)
}

func assertPublishedHistory(t *testing.T, root Root, first PublishReceipt) {
	t.Helper()
	ctx := context.Background()
	b := validBundle()
	old, err := root.QueryBundle(ctx, b.Project, b.ID, 1)
	if err != nil || old.Objective != "objective" {
		t.Fatalf("history: %+v %v", old, err)
	}
	current, err := root.QueryBundle(ctx, b.Project, b.ID, 0)
	if err != nil || current.Objective != "replacement" {
		t.Fatalf("current: %+v %v", current, err)
	}
	old.Tasks[0].Workflow.Units[0].Key = "mutated"
	reread, err := root.QueryBundle(ctx, b.Project, b.ID, 1)
	if err != nil || reflect.DeepEqual(old, reread) {
		t.Fatal("query aliases persisted content", err)
	}
	if _, err := root.QueryBundle(ctx, "other", b.ID, 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("scope: %v", err)
	}
	replay, err := root.Publish(ctx, PublishCommand{Project: "project", CommandID: "publish", Bundle: validBundle()})
	if err != nil || replay != first {
		t.Fatalf("reopen receipt: %+v %v", replay, err)
	}
}

func TestPublishAtomicFailure(t *testing.T) {
	ctx := context.Background()
	db := fileDatabase(t, storePath(t))
	root, err := Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	// Fail after definitions/projections have been inserted, at the audit boundary.
	if _, err := db.Exec("CREATE TRIGGER reject_publish BEFORE INSERT ON flow_events BEGIN SELECT RAISE(ABORT,'injected'); END"); err != nil {
		t.Fatal(err)
	}
	c := PublishCommand{Project: "project", CommandID: "publish", Bundle: validBundle()}
	if _, err := root.Publish(ctx, c); err == nil {
		t.Fatal("injected failure accepted")
	}
	for _, table := range []string{"flow_goals", "flow_tasks", "flow_graphs", "flow_work_progress", "flow_events", "flow_receipts"} {
		var count int
		if err := db.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil || count != 0 {
			t.Fatalf("partial %s: %d %v", table, count, err)
		}
	}
	if _, err := db.Exec("DROP TRIGGER reject_publish"); err != nil {
		t.Fatal(err)
	}
	if _, err := root.Publish(ctx, c); err != nil {
		t.Fatal(err)
	}
}
