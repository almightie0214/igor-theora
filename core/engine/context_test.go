package engine

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// newPacketDeps creates only SQLite and role contracts. Git deliberately stays
// a nil interface: direct packet/spec calls must not inspect a repository.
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
		tasks[i].GoalID, tasks[i].Title, tasks[i].Spec = "g1", tasks[i].ID, "Implement "+tasks[i].ID
		tasks[i].Status = graph.Pending
	}
	if err := db.AddGoal(context.Background(), graph.Goal{ID: "g1", Title: "Fixture", Spec: "Offline task lifecycle"}, tasks, nil); err != nil {
		t.Fatal(err)
	}
	roles := filepath.Join(dir, "roles")
	for _, role := range []string{"implementer", "reviewer", "maestro", "briefer"} {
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
	model := func(name string) Role { return Role{Provider: "codex", Model: name, ContextTokens: 166667} }
	return Deps{Store: db, Clock: newClock(), Provider: &testProvider{scripts: map[string]script{}, counts: map[string]int{}},
		ProjectPath: dir, Branch: "main", RoleContractsDir: roles, Limits: fixtureLimits(),
		Roles:  Roles{Implementer: model("implementer"), Reviewer: model("reviewer"), Maestro: model("maestro"), Briefer: model("briefer")},
		Logger: slog.New(slog.NewJSONHandler(&testLog{}, nil))}
}

func TestInputCapDerivedFromContextTokens(t *testing.T) {
	t.Parallel()
	deps := newPacketDeps(t, oneTask())
	tokens, source, err := config.ResolveContextTokens("implementer", config.Role{Provider: "codex", Model: "gpt-6.1-sol"}, nil)
	if err != nil || source != "table" {
		t.Fatalf("table window = %d, %s, %v", tokens, source, err)
	}
	deps.Roles.Implementer.ContextTokens = tokens
	deps.Roles.Reviewer.ContextTokens = 500000
	e := New(deps)
	a := &attemptState{task: graph.Task{GoalID: "g1", ID: "t1"}, worktree: deps.ProjectPath, round: 1}
	spec := e.agentSpec(context.Background(), a, "implementer")
	if spec.Limits.MaxInputChars != 2520000 {
		t.Fatalf("implementer agent spec cap = %d", spec.Limits.MaxInputChars)
	}
	spec = e.agentSpec(context.Background(), a, "reviewer")
	if spec.Limits.MaxInputChars != 1200000 {
		t.Fatalf("reviewer agent spec cap = %d", spec.Limits.MaxInputChars)
	}
	deps.Roles.Reviewer.ContextTokens = 7
	e = New(deps)
	if got := e.agentSpec(context.Background(), a, "reviewer").Limits.MaxInputChars; got != 16 {
		t.Fatalf("integer character conversion = %d; want 16", got)
	}
	// Validate settings directly: validateDeps would reject nil Git before it
	// reached the context-window validation, giving a non-discriminating test.
	if err := validateSettings(Settings{Roles: deps.Roles, Limits: deps.Limits}); err != nil {
		t.Fatal(err)
	}
	for _, tokens := range []int{0, -1} {
		deps.Roles.Reviewer.ContextTokens = tokens
		if err := validateSettings(Settings{Roles: deps.Roles, Limits: deps.Limits}); err == nil {
			t.Fatalf("engine accepted unresolved window %d", tokens)
		}
	}
}
