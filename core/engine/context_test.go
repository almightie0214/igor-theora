package engine

import (
	"context"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
)

func TestInputCapDerivedFromContextTokens(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	tokens, source, err := config.ResolveContextTokens("implementer", config.Role{Provider: "codex", Model: "gpt-6.1-sol"}, nil)
	if err != nil || source != "table" {
		t.Fatalf("table window = %d, %s, %v", tokens, source, err)
	}
	f.deps.Roles.Implementer.ContextTokens = tokens
	f.deps.Roles.Reviewer.ContextTokens = 500000
	f.e = New(f.deps)
	a := &attemptState{task: f.task("t1"), worktree: f.dir, round: 1}
	spec := f.e.agentSpec(context.Background(), a, "implementer")
	if spec.Limits.MaxInputChars != 2520000 {
		t.Fatalf("implementer agent spec cap = %d", spec.Limits.MaxInputChars)
	}
	spec = f.e.agentSpec(context.Background(), a, "reviewer")
	if spec.Limits.MaxInputChars != 1200000 {
		t.Fatalf("reviewer agent spec cap = %d", spec.Limits.MaxInputChars)
	}
	f.deps.Roles.Reviewer.ContextTokens = 7
	f.e = New(f.deps)
	if got := f.e.agentSpec(context.Background(), a, "reviewer").Limits.MaxInputChars; got != 16 {
		t.Fatalf("integer character conversion = %d; want 16", got)
	}
	for _, tokens := range []int{0, -1} {
		f.deps.Roles.Reviewer.ContextTokens = tokens
		if err := validateDeps(f.deps); err == nil {
			t.Fatalf("engine accepted unresolved window %d", tokens)
		}
	}
}
