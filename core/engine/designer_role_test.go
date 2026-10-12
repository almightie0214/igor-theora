package engine

import (
	"errors"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestEngineDesignStageUsesDesignerRole(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	designer := Role{Provider: "claude", Model: "draft-model", Effort: "low", ContextTokens: 12345, Fallback: []codex.Target{{Provider: "xai", Model: "grok-4.7", Effort: "high"}}}
	f.e.deps.Roles.Designer = designer
	a := &attemptState{task: oneTask()[0], worktree: f.e.deps.ProjectPath, stage: "design", round: 1}
	spec := f.e.agentSpec(f.ctx, a, "designer")
	if spec.ProviderName != designer.Provider || spec.Model != designer.Model || spec.Effort != designer.Effort || spec.ContextTokens != designer.ContextTokens || !reflect.DeepEqual(spec.Fallback, designer.Fallback) {
		t.Fatal(spec)
	}
	f.e.providerMu.Lock()
	f.e.pauseAuth("theora-designer/designer", 1, "design", errors.New("rejected"))
	got := f.e.authRole()
	f.e.providerMu.Unlock()
	if f.e.authProvider != "claude" || f.e.authStage != "design" || !reflect.DeepEqual(got, designer) {
		t.Fatal(f.e.authProvider, f.e.authStage, got)
	}
}

func TestDesignerRoleFillAndReload(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	original := f.e.settings()
	if !reflect.DeepEqual(original.Roles.Designer, original.Roles.Maestro) {
		t.Fatal(original.Roles)
	}
	next := original
	next.Roles.Maestro = Role{Provider: "xai", Model: "grok-4.7", ContextTokens: 500000, Fallback: []codex.Target{{Provider: "claude", Model: "claude-opus-4-6"}}}
	next.Roles.Designer = Role{}
	useSettings(f, next)
	f.e.reloadSettings(f.ctx)
	if !reflect.DeepEqual(f.e.settings().Roles.Designer, next.Roles.Maestro) {
		t.Fatal(f.e.settings())
	}
	next.Roles.Designer = Role{Provider: "codex", Model: "draft-model", ContextTokens: 1000}
	useSettings(f, next)
	f.e.reloadSettings(f.ctx)
	if !reflect.DeepEqual(f.e.settings().Roles.Designer, next.Roles.Designer) {
		t.Fatal(f.e.settings())
	}
}
