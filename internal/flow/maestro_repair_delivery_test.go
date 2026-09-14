package flow_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	maestro "github.com/almightie0214/igor-theora/internal/maestro/incident"
)

type lostRepairResponse struct {
	flow.Root
	lost bool
}

func (p *lostRepairResponse) ApplyConflictRepair(ctx context.Context, c flow.ConflictRepairCommand) (flow.ConflictRepairReceipt, error) {
	r, err := p.Root.ApplyConflictRepair(ctx, c)
	if err == nil && !p.lost {
		p.lost = true
		return flow.ConflictRepairReceipt{}, errors.New("repair response lost after Flow commit")
	}
	return r, err
}

func TestMaestroRepairDeliveryActualFlowReopen(t *testing.T) {
	ctx := context.Background()
	r, reopen := flow.MaestroRepairDeliveryFixture(t)
	path := filepath.Join(t.TempDir(), "maestro.db")
	db, s := openDeliveryStore(t, path)
	n, analysis := acceptedDeliveryAnalysis(t, r, s)
	a := maestro.RepairAssessment{Project: n.Project, Goal: n.Goal, Task: n.Task, Notification: n.Identity, Revision: analysis.Revision,
		Target: n.IntegrationGitTargetKey, Head: n.Evidence.Head, EffectsSettled: true, PolicyReference: "policy", ScopeReference: "scope", AuthorityReference: "authority", BudgetReference: "budget",
		RemainingRepairs: 2, WithinScope: true, Allowed: []flow.ConflictRepairAction{flow.ConflictReprepare}}
	a.BudgetAvailable = true
	peer := &lostRepairResponse{Root: r}
	if _, err := s.DeliverRepair(ctx, peer, n.Project, n.Identity, a); err == nil {
		t.Fatal("response loss hidden")
	}
	before, err := s.QueryRepair(ctx, n.Project, n.Identity)
	if err != nil || before.Receipt != nil {
		t.Fatal(before, err)
	}
	bundle, err := r.QueryBundle(ctx, n.Project, n.Goal, 0)
	if err != nil {
		t.Fatal(err)
	}
	r = reopen(r)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, s = openDeliveryStore(t, path)
	receipt, err := s.DeliverRepair(ctx, r, n.Project, n.Identity, maestro.RepairAssessment{})
	if err != nil || receipt.Action != flow.ConflictReprepare {
		t.Fatal(receipt, err)
	}
	latest, err := r.QueryBundle(ctx, n.Project, n.Goal, 0)
	if err != nil || !reflect.DeepEqual(bundle, latest) {
		t.Fatal("replay changed Flow graph", err)
	}
	after, err := s.QueryRepair(ctx, n.Project, n.Identity)
	if err != nil || !reflect.DeepEqual(before.Command, after.Command) || after.Receipt == nil {
		t.Fatal(after, err)
	}
	assertDeliveryCompletion(t, latest)
}

func openDeliveryStore(t *testing.T, path string) (*sql.DB, *maestro.ConflictIncidents) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s, err := maestro.OpenConflictIncidents(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	return db, s
}

func assertDeliveryCompletion(t *testing.T, latest flow.GoalBundle) {
	t.Helper()
	for _, task := range latest.Tasks {
		for _, node := range task.Graph.Development.Nodes {
			if node.Stage == flow.DevelopmentPublish && !node.Retired && len(task.Graph.CompletionNodes) == 1 && task.Graph.CompletionNodes[0] == node.ID {
				return
			}
		}
	}
	t.Fatal("repair replaced final Publish completion")
}

func acceptedDeliveryAnalysis(t *testing.T, r flow.Root, s *maestro.ConflictIncidents) (flow.IntegrationConflictNotification, flow.ConflictAnalysisReceipt) {
	t.Helper()
	ctx := context.Background()
	if err := s.Reconcile(ctx, r, "p"); err != nil {
		t.Fatal(err)
	}
	ns, err := r.QueryIntegrationConflicts(ctx, "p", false)
	if err != nil || len(ns) != 1 {
		t.Fatal(ns, err)
	}
	n := ns[0]
	item, err := s.Query(ctx, "p", n.Identity)
	if err != nil || item.Analysis == nil {
		t.Fatal(item, err)
	}
	q, err := r.Claim(ctx, flow.ClaimCommand{Project: "p", Goal: n.Goal, CommandID: "delivery-analysis", ReplayClass: flow.ReplaySideEffectFree})
	if err != nil || q.Request == nil {
		t.Fatal(q, err)
	}
	payload := maestroRepairPayload(t, s, n)
	request := q.Request
	_, err = r.Settle(ctx, flow.SettleCommand{Project: "p", CommandID: "delivery-result", ResultID: "delivery-result", RunID: request.RunID, Epoch: request.Epoch, ClaimToken: request.ClaimToken,
		Class: "success", EffectState: "settled", Outcome: "analyzed", ReplayClass: flow.ReplayUnknown, Outputs: []flow.ArtifactOutput{{Port: "repair_proposal", Type: "repair_proposal", Version: 1, Payload: payload, Digest: sha256.Sum256(payload)}}})
	if err != nil {
		t.Fatal(err)
	}
	return n, *item.Analysis
}
