package flow

import (
	"context"
	"errors"
	"testing"
)

func TestPublishRejectsWithoutMutation(t *testing.T) {
	ctx := context.Background()
	db := fileDatabase(t, storePath(t))
	root, err := Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	base := PublishCommand{Project: "project", CommandID: "first", Bundle: validBundle()}
	if _, err := root.Publish(ctx, base); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name   string
		change func(*PublishCommand)
		want   error
	}{
		{"goal key", func(c *PublishCommand) { c.Bundle.ID = "other" }, ErrIdentityConflict},
		{"task identity", func(c *PublishCommand) {
			c.Bundle.ID = "other"
			c.Bundle.Key = "other"
			c.Bundle.Graph.ID = "other-graph"
		}, ErrIdentityConflict},
		{"graph identity", func(c *PublishCommand) { c.Bundle.ID = "other"; c.Bundle.Key = "other" }, ErrIdentityConflict},
		{"scope", func(c *PublishCommand) { c.Project = "other" }, nil},
		{"invalid graph", func(c *PublishCommand) { c.Bundle.Tasks[0].Workflow.Required = nil }, nil},
		{"stale goal revision", func(c *PublishCommand) { c.ExpectedCurrentRevision = 2; c.Bundle.Graph.Revision = 2 }, ErrRevisionConflict},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := PublishCommand{Project: "project", CommandID: tt.name, Bundle: validBundle()}
			tt.change(&c)
			_, err := root.Publish(ctx, c)
			if err == nil {
				t.Fatal("accepted invalid command")
			}
			if tt.want != nil && !errors.Is(err, tt.want) {
				t.Fatalf("%v", err)
			}
		})
	}
	for table, want := range map[string]int{"flow_goals": 1, "flow_tasks": 1, "flow_graphs": 1, "flow_work_progress": 2, "flow_work_units": 2, "flow_workflows": 1, "flow_events": 1, "flow_receipts": 1} {
		var count int
		if err := db.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil || count != want {
			t.Fatalf("%s: %d %v", table, count, err)
		}
	}
}

func TestReplacementRemovesCurrentDefinitions(t *testing.T) {
	ctx := context.Background()
	db := fileDatabase(t, storePath(t))
	root, err := Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	b := validBundle()
	if _, err := root.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "first", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	b.Graph.Revision = 2
	task := &b.Tasks[0]
	task.ID = "new-task"
	task.Key = "new-task"
	task.Workflow.WorkflowRun = "new-exec"
	task.Workflow.Units = task.Workflow.Units[:1]
	task.Workflow.Units[0].ID = "new-node"
	task.Workflow.Requirements = nil
	task.Workflow.Required = []WorkID{"new-node"}
	if _, err := root.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "replace", ExpectedCurrentRevision: 1, Bundle: b}); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM flow_work_progress p JOIN flow_tasks t ON t.project=p.project AND t.workflow_id=p.workflow_id WHERE p.id IN ('n-a','n-b')").Scan(&count); err != nil || count != 0 {
		t.Fatalf("obsolete nodes: %d %v", count, err)
	}
	if err := db.QueryRow("SELECT count(*) FROM flow_tasks WHERE workflow_id IS NOT NULL").Scan(&count); err != nil || count != 1 {
		t.Fatalf("current tasks: %d %v", count, err)
	}
	old, err := root.QueryBundle(ctx, b.Project, b.ID, 1)
	if err != nil || old.Tasks[0].ID != "task-id" {
		t.Fatalf("history lost: %+v %v", old, err)
	}
	current, err := root.QueryBundle(ctx, b.Project, b.ID, 0)
	if err != nil || current.Tasks[0].ID != "new-task" {
		t.Fatalf("stale current: %+v %v", current, err)
	}
}
