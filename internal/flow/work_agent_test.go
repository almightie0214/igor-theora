package flow

import (
	"context"
	"crypto/sha256"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/crew"
)

func TestProjectWorkAgentSelectionAndAtomicClaim(t *testing.T) {
	r, owner, command, work := workAgentReviewFixture(t)
	project := ProjectKey(command.Project)
	registry := flowWorkRegistryFixture(t, owner, command.Project)
	called := false
	plan, err := r.PlanProjectWorkAgents(t.Context(), project, registry, func(_ context.Context, got WorkRequirement, candidates []WorkAgentCandidate) (string, error) {
		called = true
		if got.Digest != work.Digest || !reflect.DeepEqual(candidateAgentIDs(candidates), []string{"distinct", "same-a", "same-b"}) {
			t.Fatalf("judge saw ineligible or mutable candidates: %+v", candidates)
		}
		return "distinct", nil
	})
	if err != nil || !called || len(plan.Selections) != 1 || plan.Selections[0].Agent != "distinct" {
		t.Fatal(plan, err)
	}
	receipt, err := r.ClaimProjectWork(t.Context(), ProjectClaimCommand{Project: project, CommandID: "assigned", ExpectedWork: expectedAdmissionWork([]WorkRequirement{work})}, plan)
	if err != nil || receipt.Request == nil {
		t.Fatal(receipt, err)
	}
	got, err := r.QueryWorkRequirement(t.Context(), *receipt.Request)
	if err != nil || got.Assignment == nil || got.Assignment.Agent != "distinct" || got.Assignment.CrewRevision != registry.Revision || got.Assignment.CrewDigest != registry.Digest || got.Assignment.ProfileDigest == ([32]byte{}) {
		t.Fatal("claim did not pin exact assignment", got.Assignment, err)
	}
}

func TestProjectWorkAgentDeterministicSelectionAndAdviceValidation(t *testing.T) {
	t.Run("indistinguishable", func(t *testing.T) {
		r, owner, command, _ := workAgentReviewFixture(t)
		project := ProjectKey(command.Project)
		registry := flowWorkRegistryFixture(t, owner, command.Project)
		registry.Candidates = registry.Candidates[2:]
		plan, err := r.PlanProjectWorkAgents(t.Context(), project, registry, func(context.Context, WorkRequirement, []WorkAgentCandidate) (string, error) {
			t.Fatal("indistinguishable profiles invoked judgment")
			return "", nil
		})
		if err != nil || plan.Selections[0].Agent != "same-a" {
			t.Fatal(plan, err)
		}
	})
	t.Run("one-candidate", func(t *testing.T) {
		r, owner, command, _ := workAgentReviewFixture(t)
		project := ProjectKey(command.Project)
		registry := flowWorkRegistryFixture(t, owner, command.Project)
		registry.Candidates = registry.Candidates[2:3]
		plan, err := r.PlanProjectWorkAgents(t.Context(), project, registry, nil)
		if err != nil || plan.Selections[0].Agent != "same-a" {
			t.Fatal(plan, err)
		}
	})
	for _, test := range []struct {
		name  string
		judge WorkAgentJudge
	}{
		{"unknown-advice", func(context.Context, WorkRequirement, []WorkAgentCandidate) (string, error) { return "missing", nil }},
		{"unavailable-advice", func(context.Context, WorkRequirement, []WorkAgentCandidate) (string, error) {
			return "", errors.New("judge unavailable")
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			r, owner, command, _ := workAgentReviewFixture(t)
			project := ProjectKey(command.Project)
			registry := flowWorkRegistryFixture(t, owner, command.Project)
			plan, err := r.PlanProjectWorkAgents(t.Context(), project, registry, test.judge)
			if err != nil || len(plan.Selections) != 1 || plan.Selections[0].Agent != "distinct" {
				t.Fatal("advice changed deterministic selection", plan, err)
			}
			assertNoWorkAgentClaim(t, r, project)
		})
	}
	t.Run("cancelled-advice", func(t *testing.T) {
		r, owner, command, _ := workAgentReviewFixture(t)
		ctx, cancel := context.WithCancel(t.Context())
		_, err := r.PlanProjectWorkAgents(ctx, ProjectKey(command.Project), flowWorkRegistryFixture(t, owner, command.Project), func(context.Context, WorkRequirement, []WorkAgentCandidate) (string, error) {
			cancel()
			return "", context.Canceled
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatal("cancellation fell back to a new assignment", err)
		}
		assertNoWorkAgentClaim(t, r, ProjectKey(command.Project))
	})
}

func TestWorkAgentSelectionPreservesAssignmentAuthorAndIndependence(t *testing.T) {
	candidates := []WorkAgentCandidate{
		{WorkAgent: WorkAgent{Agent: "author", Role: "reviewer"}, Output: "findings_and_verdict", Skills: "same", Tools: "same"},
		{WorkAgent: WorkAgent{Agent: "other", Role: "reviewer"}, Output: "findings_and_verdict", Skills: "same", Tools: "same"},
	}
	work := WorkRequirement{Work: WorkContract{Role: "reviewer", Output: "findings_and_verdict"}, Assignment: &WorkAssignment{WorkAgent: WorkAgent{Agent: "other", Role: "reviewer"}}}
	selected, err := selectWorkAgent(t.Context(), work, candidates, func(context.Context, WorkRequirement, []WorkAgentCandidate) (string, error) {
		t.Fatal("existing assignment invoked judgment")
		return "", nil
	})
	if err != nil || selected.Agent != "other" {
		t.Fatal(selected, err)
	}
	work.Assignment, work.Work.Agent = nil, "author"
	selected, err = selectWorkAgent(t.Context(), work, candidates, nil)
	if err != nil || selected.Agent != "author" {
		t.Fatal("original author changed", selected, err)
	}
	work.Work.Agent, work.ExcludedAgents = "", []string{"author"}
	selected, err = selectWorkAgent(t.Context(), work, candidates, nil)
	if err != nil || selected.Agent != "other" {
		t.Fatal("reviewer reused task author", selected, err)
	}
	work.ExcludedAgents = nil
	selected, err = selectWorkAgent(t.Context(), work, candidates[:1], nil)
	if err != nil || selected.Agent != "author" {
		t.Fatal("independent task could not share profile", selected, err)
	}
}

func TestProjectWorkAgentStalePremisesRollback(t *testing.T) {
	for _, stale := range []string{"work", "crew"} {
		t.Run(stale, func(t *testing.T) {
			r, owner, command, work := workAgentReviewFixture(t)
			project := ProjectKey(command.Project)
			registry := flowWorkRegistryFixture(t, owner, command.Project)
			plan, err := r.PlanProjectWorkAgents(t.Context(), project, registry, nil)
			if err != nil {
				t.Fatal(err)
			}
			if stale == "work" {
				scope, err := r.QueryExecutionScope(t.Context(), project)
				if err != nil {
					t.Fatal(err)
				}
				caller := ExecutionPolicyCaller{Project: project, Principal: "operator", Operator: true, AuthorityRevision: "test", CrewCeiling: ExecutionLimits{}, ProjectCeiling: ExecutionLimits{}}
				if _, err = r.SetExecutionPaused(t.Context(), caller, SetExecutionPausedCommand{Project: project, CommandID: "pause", ExpectedScopeRevision: scope.Revision, Paused: true, Reason: "changed authority"}); err != nil {
					t.Fatal(err)
				}
			} else {
				command.Command, command.ExpectedRevision = "changed", registry.Revision
				command.Registry.Agents = command.Registry.Agents[1:]
				if _, err = owner.Publish(t.Context(), command); err != nil {
					t.Fatal(err)
				}
			}
			_, err = r.ClaimProjectWork(t.Context(), ProjectClaimCommand{Project: project, CommandID: "stale-" + stale, ExpectedWork: expectedAdmissionWork([]WorkRequirement{work})}, plan)
			if !errors.Is(err, ErrWorkRequirementStale) {
				t.Fatal("stale assignment admitted", err)
			}
			assertNoWorkAgentClaim(t, r, project)
		})
	}
}

func TestProjectWorkAgentCrewPublishRaceIsAtomic(t *testing.T) {
	r, owner, command, work := workAgentReviewFixture(t)
	project := ProjectKey(command.Project)
	registry := flowWorkRegistryFixture(t, owner, command.Project)
	plan, err := r.PlanProjectWorkAgents(t.Context(), project, registry, nil)
	if err != nil {
		t.Fatal(err)
	}
	command.Command, command.ExpectedRevision = "racing-publish", registry.Revision
	command.Registry.Agents = command.Registry.Agents[1:]
	start := make(chan struct{})
	var wg sync.WaitGroup
	var claim ClaimReceipt
	var claimErr, publishErr error
	wg.Go(func() {
		<-start
		claim, claimErr = r.ClaimProjectWork(t.Context(), ProjectClaimCommand{Project: project, CommandID: "racing-claim", ExpectedWork: expectedAdmissionWork([]WorkRequirement{work})}, plan)
	})
	wg.Go(func() {
		<-start
		_, publishErr = owner.Publish(t.Context(), command)
	})
	close(start)
	wg.Wait()
	var assignments, runs int
	if err := r.store.db.QueryRow(`SELECT count(*) FROM flow_run_agents WHERE project=?`, command.Project).Scan(&assignments); err != nil {
		t.Fatal(err)
	}
	if err := r.store.db.QueryRow(`SELECT count(*) FROM flow_runs WHERE project=? AND node_id=?`, command.Project, work.Request.Node).Scan(&runs); err != nil {
		t.Fatal(err)
	}
	if claimErr == nil {
		if claim.Request == nil || assignments != 1 || runs != 1 {
			t.Fatal("claim committed partially", claim, assignments, runs)
		}
	} else if assignments != 0 || runs != 0 {
		t.Fatal("rolled back claim left assignment", claimErr, assignments, runs)
	}
	if publishErr != nil && claimErr != nil && assignments != 0 {
		t.Fatal("failed race retained authority", publishErr, claimErr)
	}
}

func candidateAgentIDs(candidates []WorkAgentCandidate) []string {
	out := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		out = append(out, candidate.Agent)
	}
	return out
}

func flowWorkRegistryFixture(t *testing.T, owner crew.Root, project crew.ProjectKey) WorkAgentRegistry {
	t.Helper()
	registry, err := owner.QueryCurrentWorkRegistry(t.Context(), project)
	if err != nil {
		t.Fatal(err)
	}
	out := WorkAgentRegistry{Project: ProjectKey(registry.Project), Revision: registry.Revision, Digest: registry.Digest}
	for _, candidate := range registry.Candidates {
		out.Candidates = append(out.Candidates, WorkAgentCandidate{WorkAgent: WorkAgent{Agent: string(candidate.Agent), Role: string(candidate.Role)}, Output: string(candidate.Output), Skills: candidate.Skills, Tools: candidate.Tools})
	}
	return out
}

func workAgentReviewFixture(t *testing.T) (Root, crew.Root, crew.PublishCommand, WorkRequirement) {
	t.Helper()
	ctx := t.Context()
	r, review := startDevelopmentReviewWork(t)
	owner, err := crew.Open(ctx, r.store.db)
	if err != nil {
		t.Fatal(err)
	}
	tools := []crew.ToolID{"workspace.read"}
	policy := crew.ToolPolicy{ToolCatalog: tools, Authority: crew.ToolAuthority{Agent: tools}, Scopes: crew.ToolScopes{Project: tools, RoomVisibility: tools, Origin: tools, ActiveCapabilities: tools}}
	roles := crew.DefaultRoles()
	reviewer := roles[1]
	content := "review contract\n"
	command := crew.PublishCommand{Project: crew.ProjectKey(review.Request.Project), Command: "crew-one",
		Registry: crew.Registry{Roles: []crew.Role{reviewer}, Agents: []crew.Agent{
			{ID: "author", Role: crew.RoleReviewer},
			{ID: "distinct", Role: crew.RoleReviewer, Tools: policy},
			{ID: "same-a", Role: crew.RoleReviewer},
			{ID: "same-b", Role: crew.RoleReviewer},
		}},
		Contracts: []crew.RoleContract{{Role: crew.RoleReviewer, Repository: t.TempDir(), Path: "roles/reviewer/agent.md", Content: content, Digest: sha256.Sum256([]byte(content))}},
		Routes:    []crew.RoleRoutePreference{{Role: crew.RoleReviewer, Provider: "fixture", Model: "fixture", Protocol: "responses", Effort: "medium"}},
	}
	if _, err = owner.Publish(ctx, command); err != nil {
		t.Fatal(err)
	}
	work, err := r.QueryAdmissionWork(ctx, review.Request.Project)
	if err != nil || len(work) != 1 || work[0].Work.Role != "reviewer" {
		t.Fatal(work, err)
	}
	return r, owner, command, work[0]
}

func startDevelopmentReviewWork(t *testing.T) (Root, WorkRequirement) {
	t.Helper()
	b := developmentSettlementBundle()
	r, err := Open(t.Context(), fileDatabase(t, storePath(t)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.Publish(t.Context(), PublishCommand{Project: b.Project, CommandID: "publish", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	if err = r.Initialize(t.Context(), RuntimePolicy{LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, b.Project)
	seed, err := r.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "seed"})
	if err != nil || seed.Request == nil {
		t.Fatal(seed, err)
	}
	if _, err = r.AssignWorkAgent(t.Context(), *seed.Request, WorkAgent{Agent: "author", Role: "implementer"}); err != nil {
		t.Fatal(err)
	}
	result := successResult(*seed.Request)
	result.Outputs = nil
	for _, port := range b.Tasks[0].Graph.Nodes[0].Outputs {
		payload := reviewFixturePayload(port.Name)
		if port.Name == "gate" {
			payload = reviewFixtureGatePayload("pass")
		}
		result.Outputs = append(result.Outputs, ArtifactOutput{Port: port.Name, Type: port.Type, Payload: payload, Digest: sha256.Sum256(payload)})
	}
	if _, err = r.Settle(t.Context(), result); err != nil {
		t.Fatal(err)
	}
	settleInitialIntegrationStages(t, r, b, "pass")
	work, err := r.QueryAdmissionWork(t.Context(), b.Project)
	if err != nil || len(work) != 1 {
		t.Fatal(work, err)
	}
	return r, work[0]
}

func assertNoWorkAgentClaim(t *testing.T, r Root, project ProjectKey) {
	t.Helper()
	var assignments int
	if err := r.store.db.QueryRow(`SELECT count(*) FROM flow_run_agents WHERE project=?`, project).Scan(&assignments); err != nil || assignments != 0 {
		t.Fatal("unexpected run assignment", assignments, err)
	}
}

func TestWorkAgentReopenRetainsAssignmentWithoutAutomaticAdmission(t *testing.T) {
	ctx := context.Background()
	r, q, db, policy := callWaitFixture(t)
	want := WorkAgent{Agent: "original", Role: "implementer"}
	got, err := r.AssignWorkAgent(ctx, q, want)
	if err != nil || got != want {
		t.Fatal(got, err)
	}
	r, err = Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Initialize(ctx, policy); err != nil {
		t.Fatal(err)
	}
	if _, err = r.AssignWorkAgent(ctx, q, want); err == nil {
		t.Fatal("stale claim assigned work")
	}
	next, err := r.ClaimProject(ctx, ProjectClaimCommand{Project: q.Project, CommandID: "transfer"})
	if err != nil || next.Request != nil || next.Reason != "execution_scope_required" {
		t.Fatal("restart automatically restored execution authority", next, err)
	}
	var retained WorkAgent
	if err = db.QueryRow(`SELECT agent,role FROM flow_work_agents WHERE project=? AND source_run=?`, q.Project, q.RunID).Scan(&retained.Agent, &retained.Role); err != nil || retained != want {
		t.Fatal("restart lost immutable author attribution", retained, err)
	}
}

func TestWorkAgentSeparatesImplementationAndReview(t *testing.T) {
	ctx := context.Background()
	r, q, _, _ := callWaitFixture(t)
	if _, err := r.AssignWorkAgent(ctx, q, WorkAgent{Agent: "employee", Role: "implementer"}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Settle(ctx, successResult(q)); err != nil {
		t.Fatal(err)
	}
	next, err := r.ClaimProject(ctx, ProjectClaimCommand{Project: q.Project, CommandID: "review"})
	if err != nil || next.Request == nil {
		t.Fatal(next, err)
	}
	if _, err = r.AssignWorkAgent(ctx, *next.Request, WorkAgent{Agent: "employee", Role: "reviewer"}); err == nil {
		t.Fatal("author reviewed own work")
	}
	if _, err = r.AssignWorkAgent(ctx, *next.Request, WorkAgent{Agent: "independent", Role: "reviewer"}); err != nil {
		t.Fatal(err)
	}
}
