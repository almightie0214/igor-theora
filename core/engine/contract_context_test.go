package engine

import (
	"context"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newPacketDeps(t *testing.T, tasks []graph.Task) Deps {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "data.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
		if _, err := os.Lstat(filepath.Join(dir, ".git")); !os.IsNotExist(err) {
			t.Errorf("packet directory contains .git: %v", err)
		}
	})
	for i := range tasks {
		tasks[i].GoalID, tasks[i].Title, tasks[i].Spec = "G-1", tasks[i].ID, "Implement "+tasks[i].ID
		tasks[i].Status = graph.Pending
	}
	if err := db.AddGoal(context.Background(), graph.Goal{ID: "G-1", Title: "Fixture", Spec: "Offline task lifecycle"}, tasks, nil); err != nil {
		t.Fatal(err)
	}
	roles := filepath.Join(dir, "roles")
	for _, role := range []string{"implementer", "reviewer"} {
		path := filepath.Join(roles, role, "agent.md")
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(strings.Repeat("Follow the task contract. ", 180)), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(roles, role, "tools.md"), []byte(role+" tool instructions."), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(roles, "tools.md"), []byte("Shared tool instructions."), 0600); err != nil {
		t.Fatal(err)
	}
	harness := filepath.Join(roles, "AGENTS.md")
	if err := os.WriteFile(harness, []byte("Common harness instructions."), 0600); err != nil {
		t.Fatal(err)
	}
	model := func(name string) Role { return Role{Provider: "codex", Model: name, ContextTokens: 166667} }
	return Deps{Store: db, Clock: newClock(), Provider: &testProvider{scripts: map[string]script{}, counts: map[string]int{}},
		ProjectPath: dir, Branch: "main", RoleContractsDir: roles, HarnessContract: harness, Limits: fixtureLimits(),
		Roles:  Roles{Implementer: model("implementer"), Reviewer: model("reviewer")},
		Logger: slog.New(slog.NewJSONHandler(&testLog{}, nil))}
}
