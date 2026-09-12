package bridge

import (
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestExecutionDefaultsWithinBothAuthorities(t *testing.T) {
	crew := flow.ExecutionLimits{Concurrency: 3}
	project := flow.ExecutionLimits{Concurrency: 2}
	d := executionDefaults(crew, project)
	if d.Concurrency != 1 || d.Budget.OutputTokens != nil || d.Budget.WallMilliseconds != nil {
		t.Fatal("product defaults must not impose a time or token limit", d)
	}
	wall, zero, tokens := uint64(60000), uint64(0), uint64(100)
	crew.Budget.WallMilliseconds = &wall
	project.Budget.InputTokens = &zero
	project.Budget.OutputTokens = &tokens
	d = executionDefaults(crew, project)
	if *d.Budget.WallMilliseconds != wall || *d.Budget.InputTokens != 0 || *d.Budget.OutputTokens != tokens {
		t.Fatal("explicit ceilings, including zero, must survive", d)
	}
	*d.Budget.WallMilliseconds = 1
	if wall != 60000 {
		t.Fatal("default aliases trusted configuration")
	}
}

func TestExecutionDefaultsSaveUsesOwnerPolicy(t *testing.T) {
	api, token, _ := localAPICapacityFixture(t, true, 2)
	c := localResult[localSettingsContext](t, api, token, "/api/settings/query", localQuery{Project: "project"})
	before := localResult[flow.ExecutionPolicyReceipt](t, api, token, "/api/flow/policy/query", localQuery{Project: "project"})
	if before.Revision != 0 {
		t.Fatal("query must not approve defaults")
	}
	saved := localResult[flow.ExecutionPolicyReceipt](t, api, token, "/api/flow/policy", flow.UpdateExecutionPolicyCommand{Project: "project", CommandID: "save-defaults", Limits: c.Defaults, Reason: "use product defaults"})
	if saved.Revision != 1 || saved.Limits.Budget.OutputTokens != nil || saved.Limits.Budget.WallMilliseconds != nil {
		t.Fatal("default proposal must become an immutable owner receipt", saved)
	}
}
