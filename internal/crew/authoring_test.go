package crew

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestAuthoringUsesExistingRoleAndTransactionalAuthority(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	db, _ := openTestStore(t, filepath.Join(t.TempDir(), "authoring.sqlite"))
	db.SetMaxOpenConns(1)
	root, err := Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	command := snapshotFixture(t)
	revision, err := root.Publish(ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	request := ResolveRequest{Project: command.Project, Revision: revision.Revision, ConfigDigest: revision.Digest, Agent: "a", Tools: []ToolID{}}
	assignment, err := root.ResolveAuthoring(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if assignment.Source.Contract.Content != command.Contracts[0].Content || len(assignment.Source.Tools) != 0 {
		t.Fatal("changed original role or expanded tools")
	}
	check := func(value AuthoringAssignment) error {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		return root.ValidateAuthoringAuthority(ctx, tx, value)
	}
	if err := check(assignment); err != nil {
		t.Fatal("same-transaction authority", err)
	}
	request.Tools = []ToolID{"workspace.read"}
	if _, err := root.ResolveAuthoring(ctx, request); err == nil {
		t.Fatal("authoring admitted tools")
	}
	changed := assignment
	changed.Source.ConfigDigest[0]++
	if err := check(changed); err == nil {
		t.Fatal("foreign authority digest accepted")
	}
	command.Command, command.ExpectedRevision = "next", revision.Revision
	if _, err := root.Publish(ctx, command); err != nil {
		t.Fatal(err)
	}
	if err := check(assignment); err == nil {
		t.Fatal("stale role authority accepted")
	}
}
