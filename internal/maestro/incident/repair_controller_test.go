package incident

import (
	"context"
	"errors"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

type assessmentPeer struct {
	*repairDeliveryPeer
	assessment    RepairAssessment
	assessmentErr error
	assessments   int
}

func (p *assessmentPeer) AssessConflictRepair(context.Context, flow.ProjectKey, string) (RepairAssessment, error) {
	p.assessments++
	if p.assessmentErr != nil {
		return RepairAssessment{}, p.assessmentErr
	}
	return p.assessment, nil
}

func TestRepairControllerUnavailableDoesNotSealDecision(t *testing.T) {
	s, peer, a, _ := repairFixture(t)
	p := &assessmentPeer{repairDeliveryPeer: &repairDeliveryPeer{conflictPeer: peer, store: s}, assessment: a, assessmentErr: errors.New("owner query unavailable")}
	if err := s.ReconcileRepairs(context.Background(), p, "p"); err == nil {
		t.Fatal("unavailable observation hidden")
	}
	if _, err := s.QueryRepair(context.Background(), "p", "source"); !errors.Is(err, flow.ErrNotFound) {
		t.Fatal("query failure permanently decided", err)
	}
	p.assessmentErr = nil
	if err := s.ReconcileRepairs(context.Background(), p, "p"); err != nil {
		t.Fatal(err)
	}
	if p.applications != 1 || p.command.Action != flow.ConflictOriginalImplementer {
		t.Fatal("recovery did not apply original decision", p.command)
	}
	items, err := s.QueryProject(context.Background(), "p")
	if err != nil || len(items) != 1 || items[0].DecisionState != "applied" || items[0].DecisionAction != flow.ConflictOriginalImplementer {
		t.Fatal("decision delivery not observable", items, err)
	}
}

func TestRepairControllerSealedReplayPrecedesFreshAssessment(t *testing.T) {
	s, peer, a, _ := repairFixture(t)
	p := &assessmentPeer{repairDeliveryPeer: &repairDeliveryPeer{conflictPeer: peer, store: s, lose: true}, assessment: a}
	if err := s.ReconcileRepairs(context.Background(), p, "p"); err == nil {
		t.Fatal("lost response hidden")
	}
	items, err := s.QueryProject(context.Background(), "p")
	if err != nil || items[0].DecisionState != "pending_delivery" {
		t.Fatal(items, err)
	}
	s, _ = reopenIncidentDatabase(t, s.db)
	p.store = s
	p.assessmentErr = errors.New("head/Crew/scope query unavailable after restart")
	if err = s.ReconcileRepairs(context.Background(), p, "p"); err != nil {
		t.Fatal(err)
	}
	if p.assessments != 1 || p.applications != 1 || p.calls != 2 {
		t.Fatal("recomputed or duplicated delivery", p.assessments, p.applications, p.calls)
	}
	if err = s.ReconcileRepairs(context.Background(), p, "p"); err != nil || p.calls != 2 {
		t.Fatal("replayed acknowledged effect", err, p.calls)
	}
}

func TestRepairControllerWaitsForAcceptedAnalysis(t *testing.T) {
	s, peer, a, _ := repairFixture(t)
	peer.observation.State = flow.NodeRunning
	peer.observation.AcceptedRun = ""
	p := &assessmentPeer{repairDeliveryPeer: &repairDeliveryPeer{conflictPeer: peer, store: s}, assessment: a}
	if err := s.ReconcileRepairs(context.Background(), p, "p"); err != nil {
		t.Fatal(err)
	}
	if p.assessments != 0 || p.applications != 0 {
		t.Fatal("unaccepted proposal consumed")
	}
}
