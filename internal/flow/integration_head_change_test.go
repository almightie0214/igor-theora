package flow

import (
	"context"
	"crypto/sha256"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func headChangeFixture(t *testing.T) (Root, SettleCommand, IntegrationIntent) {
	t.Helper()
	return headChangeRoundsFixture(t, 3)
}

func headChangeRoundsFixture(t *testing.T, rounds uint32) (Root, SettleCommand, IntegrationIntent) {
	t.Helper()
	r, c := integrationPublishRoundsFixture(t, rounds)
	a, err := r.AdmitIntegration(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	result := developmentStageResult(c.Request, DevelopmentPublish, DevelopmentHeadChanged, "head-change")
	e := IntegrationHeadChangeEvidence{Intent: a.Intent.Identity, Reservation: a.Intent.Reservation, Binding: c.Candidate.Binding, IntegrationGitTargetKey: c.Candidate.IntegrationGitTargetKey, IntegrationBranchRef: c.Candidate.IntegrationBranchRef, ObservedHead: strings.Repeat("e", 40), NotStarted: true}
	result.Outputs[0].Payload = canonicalJSON(e)
	result.Outputs[0].Digest = sha256.Sum256(result.Outputs[0].Payload)
	return r, result, a.Intent
}

func TestIntegrationHeadChangeAtomicSettlementAndReplay(t *testing.T) {
	r, c, i := headChangeFixture(t)
	ctx := context.Background()
	p, err := r.PlanDevelopment(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := r.SettleDevelopment(ctx, c, DevelopmentExpansionApplication{Plan: p})
	if err != nil {
		t.Fatal(err)
	}
	r = reopenDevelopmentDatabase(t, r)
	replay, err := r.SettleDevelopment(ctx, c, DevelopmentExpansionApplication{})
	if err != nil || !reflect.DeepEqual(receipt, replay) {
		t.Fatal(replay, err)
	}
	c.CommandID = "duplicate-head-change"
	replay, err = r.SettleDevelopment(ctx, c, DevelopmentExpansionApplication{})
	if err != nil || !reflect.DeepEqual(receipt, replay) {
		t.Fatal(replay, err)
	}
	intent, err := r.QueryIntegrationIntent(ctx, c.Project, i.Identity)
	if err != nil || intent.State != "head_changed" {
		t.Fatal(intent, err)
	}
	queue, err := r.QueryIntegrationQueue(ctx, i.Candidate.IntegrationGitTargetKey)
	if err != nil || len(queue) != 2 || queue[0].Reserved || !queue[1].Reserved || queue[1].Round != 2 {
		t.Fatal(queue, err)
	}
	assertHeadChangeRevision(t, r, i, p)
}

func assertHeadChangeRevision(t *testing.T, r Root, i IntegrationIntent, p DevelopmentExpansionPlan) {
	t.Helper()
	b, err := r.QueryBundle(context.Background(), i.Request.Project, i.Request.Goal, 0)
	if err != nil {
		t.Fatal(err)
	}
	g := lineageTask(b, i.Request.Task).Graph
	if len(g.CompletionNodes) != 1 || g.CompletionNodes[0] != p.AddNodes[3].ID {
		t.Fatal(g.CompletionNodes)
	}
	for _, edge := range g.Edges {
		if edge.To == p.AddNodes[2].ID && edge.Input == "preparation" && edge.From != p.AddNodes[0].ID {
			t.Fatal("reused old preparation")
		}
		if edge.To == p.AddNodes[2].ID && edge.Input == "gate" && edge.From != p.AddNodes[1].ID {
			t.Fatal("reused old gate")
		}
	}
	var state string
	if err := r.store.db.QueryRow("SELECT state FROM flow_tasks WHERE project=? AND id=?", i.Request.Project, i.Request.Task).Scan(&state); err != nil || state != "active" {
		t.Fatal(state, err)
	}
}

func TestIntegrationHeadChangeRejectsUnknownOrMismatchedEvidence(t *testing.T) {
	for _, name := range []string{"unknown", "head", "tree", "intent", "reservation", "target"} {
		t.Run(name, func(t *testing.T) {
			r, c, _ := headChangeFixture(t)
			var e IntegrationHeadChangeEvidence
			if err := decodeReviewJSON(c.Outputs[0].Payload, &e); err != nil {
				t.Fatal(err)
			}
			switch name {
			case "unknown":
				e.NotStarted = false
			case "head":
				e.ObservedHead = e.Binding.Head
			case "tree":
				e.Binding.Tree = strings.Repeat("f", 40)
			case "intent":
				e.Intent = "foreign"
			case "reservation":
				e.Reservation = "foreign"
			case "target":
				e.IntegrationGitTargetKey = "foreign"
			}
			c.Outputs[0].Payload = canonicalJSON(e)
			c.Outputs[0].Digest = sha256.Sum256(c.Outputs[0].Payload)
			p, err := r.PlanDevelopment(context.Background(), c)
			if err != nil {
				t.Fatal(err)
			}
			_, err = r.SettleDevelopment(context.Background(), c, DevelopmentExpansionApplication{Plan: p})
			if err == nil {
				t.Fatal("unsafe head change accepted")
			}
			if name == "unknown" && !errors.Is(err, ErrIntegrationReconciliationRequired) {
				t.Fatal(err)
			}
			var count int
			if err := r.store.db.QueryRow("SELECT count(*) FROM flow_integration_settlements").Scan(&count); err != nil || count != 0 {
				t.Fatal(count, err)
			}
		})
	}
}

func TestIntegrationHeadChangePlansFreshReviewRound(t *testing.T) {
	r, admission := integrationPublishFixture(t)
	c := developmentStageResult(admission.Request, DevelopmentPublish, DevelopmentHeadChanged, "head-change")
	p, err := r.PlanDevelopment(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	stages := []DevelopmentStage{DevelopmentPrepare, DevelopmentGate, DevelopmentReview, DevelopmentPublish}
	if len(p.AddNodes) != len(stages) || p.TaskState != TaskActive {
		t.Fatalf("head change did not create a fresh round: %+v", p)
	}
	for i, n := range p.AddNodes {
		if n.Stage != stages[i] || n.Round != 2 {
			t.Fatalf("wrong round: %+v", n)
		}
	}
	if p.AddEdges[0].From != admission.Request.Node || p.AddEdges[0].Outcome != string(DevelopmentHeadChanged) {
		t.Fatalf("head change entry escaped its source boundary: %+v", p.AddEdges[0])
	}
	if len(p.CompletionNodes) != 1 || p.CompletionNodes[0] == admission.Request.Node {
		t.Fatal("old Publish remains a completion leaf")
	}
}
