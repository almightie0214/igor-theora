package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestRepairDelegationNilHasCanonicalScopeEncoding(t *testing.T) {
	scope := ProcessDelegationScope{Goal: "g", Task: "t", Kinds: []string{"gate"}}
	want := `{"Goal":"g","Task":"t","IntentDigest":[` + strings.Repeat("0,", 31) + `0],"GitRepository":"","WorktreeRoot":"","ScratchRoot":"","GoExecutable":"","IntegrationGitTarget":{"RepositoryRefKey":"","Kind":"","GitRepository":"","BranchRef":"","Identity":""},"Kinds":["gate"]}`
	raw, err := json.Marshal(scope)
	if err != nil || string(raw) != want || ProcessDelegationScopeDigest(scope) != sha256.Sum256([]byte(want)) {
		t.Fatal("nil repair changed the canonical Task scope", string(raw), err)
	}
	scope.Repair = &DelegatedRepairPolicy{PolicyReference: "policy", ScopeReference: "scope", AuthorityReference: "authority", BudgetReference: "budget", MaxRepairs: 2, Allowed: []string{"reprepare"}}
	if ProcessDelegationScopeDigest(scope) == sha256.Sum256([]byte(want)) {
		t.Fatal("repair addition did not change scope identity")
	}
}

func TestRepairDelegationRequiresExplicitGrantAndRetainsPolicy(t *testing.T) {
	s, caller, c, _ := delegationFixture(t)
	ctx := context.Background()
	first, err := s.DelegateProcess(ctx, caller, c)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.ValidateTaskDelegation(ctx, c.Project, caller.PolicyRevision, c.Scope); err != nil {
		t.Fatal("Task without repairs became unavailable", err)
	}
	c.Scope.Repair = &DelegatedRepairPolicy{PolicyReference: "policy", ScopeReference: "scope", AuthorityReference: caller.PolicyRevision, BudgetReference: "budget", MaxRepairs: 2, Allowed: []string{"reprepare", "original_implementer_resume"}}
	if _, err = s.ValidateTaskDelegation(ctx, c.Project, caller.PolicyRevision, c.Scope); !errors.Is(err, ErrDelegationUnavailable) {
		t.Fatal("repair authority appeared without operator approval", err)
	}
	c.Command, c.Expected = "approve-repair", first.ID
	c.ScopeDigest = ProcessDelegationScopeDigest(c.Scope)
	grant, err := s.DelegateProcess(ctx, caller, c)
	if err != nil {
		t.Fatal(err)
	}
	c.Scope.Repair.Allowed[0] = "isolated_fixer"
	if grant.Payload.Scope.Repair.Allowed[0] != "reprepare" {
		t.Fatal("caller mutated retained grant")
	}
	reopened, err := OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	proof, err := reopened.ValidateTaskDelegation(ctx, c.Project, caller.PolicyRevision, grant.Payload.Scope)
	if err != nil || proof.ID != grant.ID {
		t.Fatal("grant lost after reopen", err)
	}
	if err = reopened.RevokeProcessDelegation(ctx, caller, c.Project, grant.ID, "revoke-repair"); err != nil {
		t.Fatal(err)
	}
	if _, err = reopened.ValidateTaskDelegation(ctx, c.Project, caller.PolicyRevision, grant.Payload.Scope); !errors.Is(err, ErrDelegationUnavailable) {
		t.Fatal("revoked repair delegation remained active", err)
	}
}
