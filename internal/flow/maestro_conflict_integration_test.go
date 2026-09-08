package flow_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	maestro "github.com/almightie0214/igor-theora/internal/maestro/incident"
)

type lostAnalysisResponse struct {
	flow.Root
	lost bool
}

func (p *lostAnalysisResponse) RequestConflictAnalysis(ctx context.Context, c flow.RequestConflictAnalysisCommand) (flow.ConflictAnalysisReceipt, error) {
	r, err := p.Root.RequestConflictAnalysis(ctx, c)
	if err == nil && !p.lost {
		p.lost = true
		return flow.ConflictAnalysisReceipt{}, errors.New("Bridge response lost")
	}
	return r, err
}

func TestMaestroConflictBridgeAndMaestroRestart(t *testing.T) {
	ctx := context.Background()
	r, reopen := flow.MaestroConflictFixture(t)
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "maestro.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s, err := maestro.OpenConflictIncidents(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	peer := &lostAnalysisResponse{Root: r}
	if err := s.Reconcile(ctx, peer, "p"); err == nil {
		t.Fatal("response loss hidden")
	}
	ns, err := r.QueryIntegrationConflicts(ctx, "p", false)
	if err != nil || len(ns) != 1 || ns[0].Receipt == nil {
		t.Fatal(ns, err)
	}
	before, err := s.Query(ctx, "p", ns[0].Identity)
	if err != nil || before.Analysis != nil {
		t.Fatal(before, err)
	}
	// Reopen both owners after Flow committed but Maestro did not seal receipt.
	r = reopen(r)
	s, err = maestro.OpenConflictIncidents(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Reconcile(ctx, r, "p"); err != nil {
		t.Fatal(err)
	}
	after, err := s.Query(ctx, "p", ns[0].Identity)
	if err != nil || after.Identity != before.Identity || !reflect.DeepEqual(before.Command, after.Command) || after.Analysis == nil {
		t.Fatal(after, err)
	}
	assertMaestroDuplicateDelivery(t, s, r)
	assertMaestroAnalysisRun(t, r, s, ns[0], *after.Analysis)
}

func assertMaestroDuplicateDelivery(t *testing.T, s *maestro.ConflictIncidents, r flow.Root) {
	t.Helper()
	ctx := context.Background()
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if err := s.Reconcile(ctx, r, "p"); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
}

func assertMaestroAnalysisRun(t *testing.T, r flow.Root, s *maestro.ConflictIncidents, n flow.IntegrationConflictNotification, receipt flow.ConflictAnalysisReceipt) {
	t.Helper()
	ctx := context.Background()
	if err := r.Initialize(ctx, flow.RuntimePolicy{Capacity: 8, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	before, err := r.QueryBundle(ctx, "p", n.Goal, 0)
	if err != nil {
		t.Fatal(err)
	}
	q, err := r.Claim(ctx, flow.ClaimCommand{Project: "p", Goal: n.Goal, CommandID: "maestro-analysis-claim", ReplayClass: flow.ReplaySideEffectFree})
	if err != nil || q.Request == nil || q.Request.Node != receipt.Node {
		t.Fatal(q, err)
	}
	duplicate, err := r.Claim(ctx, flow.ClaimCommand{Project: "p", Goal: n.Goal, CommandID: "maestro-duplicate-claim"})
	if err != nil || duplicate.Request != nil {
		t.Fatal(duplicate, err)
	}
	payload := maestroRepairPayload(t, s, n)
	request := q.Request
	_, err = r.Settle(ctx, flow.SettleCommand{Project: "p", CommandID: "analysis-result", RunID: request.RunID, Epoch: request.Epoch, ClaimToken: request.ClaimToken, ResultID: "analysis-result", Class: "success", Outcome: "analyzed", EffectState: "settled", ReplayClass: flow.ReplayUnknown, Outputs: []flow.ArtifactOutput{{Port: "repair_proposal", Type: "repair_proposal", Version: 1, Payload: payload, Digest: sha256.Sum256(payload)}}})
	if err != nil {
		t.Fatal(err)
	}
	out, err := s.ObserveAnalysis(ctx, r, "p", n.Identity)
	if err != nil || out.AcceptedRun != request.RunID || out.Proposal == nil || !reflect.DeepEqual(out.Proposal.Payload, payload) {
		t.Fatal(out, err)
	}
	assertMaestroRepairDecision(t, r, s, n, receipt)
	assertMaestroCompletionPreserved(t, r, s, n, before)
}

func assertMaestroCompletionPreserved(t *testing.T, r flow.Root, s *maestro.ConflictIncidents, n flow.IntegrationConflictNotification, before flow.GoalBundle) {
	t.Helper()
	ctx := context.Background()
	item, err := s.Query(ctx, "p", n.Identity)
	if err != nil || item.State != maestro.IncidentInvestigating {
		t.Fatal(item, err)
	}
	runtime, err := r.QueryRuntime(ctx, "p", n.Goal)
	if err != nil || runtime.Tasks[n.Task] != flow.TaskParked || !reflect.DeepEqual(before.Tasks[0].Graph.CompletionNodes, runtime.Snapshot.Bundle.Tasks[0].Graph.CompletionNodes) {
		t.Fatal(runtime, err)
	}
	count := 0
	for _, node := range runtime.Snapshot.Bundle.Tasks[0].Graph.Nodes {
		if node.ConflictAnalysis != nil {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("analysis nodes: %d", count)
	}
}
