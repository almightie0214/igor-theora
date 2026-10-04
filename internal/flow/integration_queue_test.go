package flow

import (
	"context"
	"crypto/sha256"
	"reflect"
	"testing"
)

func integrationBundle(project ProjectKey, target string, priority int) GoalBundle {
	b := developmentSettlementBundle()
	b.Project = project
	b.Tasks[0].Priority = priority
	g := &b.Tasks[0].Workflow
	g.Development.IntegrationGitTargetKey = target
	g.Units, g.Requirements, g.Development.Units = g.Units[:1], nil, nil
	for _, stage := range []DevelopmentStage{DevelopmentPrepare, DevelopmentGate, DevelopmentReview, DevelopmentPublish} {
		binding := DevelopmentWorkBinding{ID: WorkID(stage), Stage: stage, Round: 1, BranchID: "main"}
		g.Development.Units = append(g.Development.Units, binding)
		n := developmentNodeFor(*g, DevelopmentExpansionWork{ID: binding.ID, Stage: stage})
		g.Units = append(g.Units, n)
		for _, p := range n.Inputs {
			from := WorkID("seed")
			switch p.Name {
			case "preparation":
				from = WorkID(DevelopmentPrepare)
			case "gate":
				from = WorkID(DevelopmentGate)
			case "review":
				from = WorkID(DevelopmentReview)
			}
			g.Requirements = append(g.Requirements, WorkDependency{From: from, To: n.ID, Kind: Consumes, Output: p.Name, Input: p.Name})
		}
	}
	for _, e := range []struct {
		from, to DevelopmentStage
		outcome  DevelopmentOutcome
	}{
		{DevelopmentPrepare, DevelopmentGate, DevelopmentClean},
		{DevelopmentGate, DevelopmentReview, DevelopmentGatePassed},
		{DevelopmentReview, DevelopmentPublish, DevelopmentReviewPassed},
	} {
		g.Requirements = append(g.Requirements, WorkDependency{From: WorkID(e.from), To: WorkID(e.to), Kind: OnOutcome, Outcome: string(e.outcome)})
	}
	return b
}

func integrationReady(t *testing.T, r Root, project ProjectKey, target string, priority int) SettleCommand {
	t.Helper()
	return integrationReadyBundle(t, r, integrationBundle(project, target, priority))
}

func integrationReadyBundle(t *testing.T, r Root, b GoalBundle) SettleCommand {
	t.Helper()
	ctx := context.Background()
	project := b.Project
	if _, err := r.Publish(ctx, PublishCommand{Project: project, CommandID: "publish", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, project)
	q, err := r.Claim(ctx, ClaimCommand{Project: project, Goal: b.ID, CommandID: "seed"})
	if err != nil || q.Request == nil {
		t.Fatalf("seed: %+v %v", q, err)
	}
	assertFixtureAuthoredWork(t, r, *q.Request, "seed")
	c := successResult(*q.Request)
	c.Outputs = nil
	for _, p := range b.Tasks[0].Workflow.Units[0].Outputs {
		data := []byte("fixture")
		c.Outputs = append(c.Outputs, ArtifactOutput{Port: p.Name, Type: p.Type, Payload: data, Digest: sha256.Sum256(data)})
	}
	joinExecutionFixture(t, r, c.Project, c.RunID)
	if _, err := r.Settle(ctx, c); err != nil {
		t.Fatal(err)
	}
	return c
}

func integrationRoot(t *testing.T) Root {
	t.Helper()
	r, err := Open(context.Background(), fileDatabase(t, storePath(t)))
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Initialize(context.Background(), RuntimePolicy{}); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestIntegrationQueueDurableReadinessOrder(t *testing.T) {
	ctx := context.Background()
	r := integrationRoot(t)
	// Identity sorting and wall clocks must not replace accepted readiness order.
	c := integrationReady(t, r, "z-first", "repo/main", 0)
	integrationReady(t, r, "a-second", "repo/main", 0)
	integrationReady(t, r, "m-third", "repo/main", 0)
	before, err := r.QueryIntegrationQueue(ctx, "repo/main")
	if err != nil || len(before) != 3 {
		t.Fatalf("queue: %+v %v", before, err)
	}
	if before[0].Project != "z-first" || before[1].Project != "a-second" || before[2].Project != "m-third" {
		t.Fatalf("order: %+v", before)
	}
	joinExecutionFixture(t, r, c.Project, c.RunID)
	if _, err := r.Settle(ctx, c); err != nil {
		t.Fatal(err)
	}
	var seq int
	var name, path string
	if err := r.store.db.QueryRow("PRAGMA database_list").Scan(&seq, &name, &path); err != nil {
		t.Fatal(err)
	}
	if err := r.store.db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, fileDatabase(t, path))
	if err != nil {
		t.Fatal(err)
	}
	after, err := reopened.QueryIntegrationQueue(ctx, "repo/main")
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("restart/replay: %+v %v", after, err)
	}
}

func TestIntegrationReservationDoesNotWaitForBatchOrHoldRuntime(t *testing.T) {
	ctx := context.Background()
	r := integrationRoot(t)
	integrationReady(t, r, "first", "repo/main", 0)
	first, err := r.Claim(ctx, ClaimCommand{Project: "first", Goal: "goal-id", CommandID: "prepare"})
	if err != nil || first.Request == nil || first.Request.Integration == nil {
		t.Fatalf("first: %+v %v", first, err)
	}
	// A running Prepare holds durable ownership, not a DB transaction/mutex.
	integrationReady(t, r, "second", "repo/main", 99)
	second, err := r.Claim(ctx, ClaimCommand{Project: "second", Goal: "goal-id", CommandID: "prepare"})
	if err != nil || second.Request != nil || second.Reason != "integration_wait" {
		t.Fatalf("second: %+v %v", second, err)
	}
	integrationReady(t, r, "independent", "repo/other", 0)
	other, err := r.Claim(ctx, ClaimCommand{Project: "independent", Goal: "goal-id", CommandID: "prepare"})
	if err != nil || other.Request == nil {
		t.Fatalf("other target: %+v %v", other, err)
	}
	reopened, err := Open(ctx, r.store.db)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := reopened.QueryIntegrationQueue(ctx, "repo/main")
	if err != nil || len(entries) != 2 {
		t.Fatalf("queue: %+v %v", entries, err)
	}
	// Higher priority is first in the query, but cannot preempt the owner.
	if entries[0].Reserved || !entries[1].Reserved || entries[1].Identity != first.Request.Integration.Identity {
		t.Fatalf("ownership changed: %+v", entries)
	}
}

func TestIntegrationQueuePriorityBeforeSequence(t *testing.T) {
	ctx := context.Background()
	r := integrationRoot(t)
	integrationReady(t, r, "early", "repo/main", 0)
	integrationReady(t, r, "priority", "repo/main", 1)
	early, err := r.Claim(ctx, ClaimCommand{Project: "early", Goal: "goal-id", CommandID: "prepare"})
	if err != nil || early.Request != nil || early.Reason != "integration_wait" {
		t.Fatalf("priority bypass: %+v %v", early, err)
	}
	high, err := r.Claim(ctx, ClaimCommand{Project: "priority", Goal: "goal-id", CommandID: "prepare"})
	if err != nil || high.Request == nil {
		t.Fatalf("priority: %+v %v", high, err)
	}
}
