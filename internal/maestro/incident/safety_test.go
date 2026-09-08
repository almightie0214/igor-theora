package incident

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestConflictIncidentConcurrentDelivery(t *testing.T) {
	ctx := context.Background()
	s, db, peer := incidentFixture(t)
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			if err := s.Reconcile(ctx, peer, "p"); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	item, err := s.Query(ctx, "p", "source")
	if err != nil || item.Analysis == nil || item.Command == nil {
		t.Fatal(item, err)
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM maestro_conflict_incidents").Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
	if _, err := s.Query(ctx, "foreign", "source"); !errors.Is(err, flow.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestConflictIncidentBindingAndObservation(t *testing.T) {
	ctx := context.Background()
	s, _, peer := incidentFixture(t)
	if err := s.Reconcile(ctx, peer, "p"); err != nil {
		t.Fatal(err)
	}
	item, err := s.Query(ctx, "p", "source")
	if err != nil {
		t.Fatal(err)
	}
	peer.n.Evidence.Head = "changed-source"
	if err := s.Reconcile(ctx, peer, "p"); !errors.Is(err, ErrConflictIncident) {
		t.Fatal(err)
	}
	peer.n = item.Source
	peer.n.Receipt = &flow.IntegrationConflictReceipt{Identity: "source", Revision: peer.n.Revision, Incident: "other-consumer"}
	if err := s.Reconcile(ctx, peer, "p"); !errors.Is(err, ErrConflictIncident) {
		t.Fatal(err)
	}
	peer.n = item.Source
	peer.n.Project = "foreign"
	if err := s.Reconcile(ctx, peer, "p"); !errors.Is(err, ErrConflictIncident) {
		t.Fatal(err)
	}
	peer.observation.State = flow.NodeSucceeded
	peer.observation.AcceptedRun = "accepted"
	peer.observation.Proposal = &flow.ClaimArtifact{Payload: []byte(`{"proposal":"park"}`)}
	out, err := s.ObserveAnalysis(ctx, peer, "p", "source")
	if err != nil || out.AcceptedRun != "accepted" || out.Proposal == nil {
		t.Fatal(out, err)
	}
	peer.observation.Receipt.Node = "forged"
	if _, err := s.ObserveAnalysis(ctx, peer, "p", "source"); !errors.Is(err, ErrConflictIncident) {
		t.Fatal(err)
	}
	after, err := s.Query(ctx, "p", "source")
	if err != nil || !reflect.DeepEqual(item, after) {
		t.Fatal(after, err)
	}
}

func TestConflictIncidentPersistenceFailureBoundaries(t *testing.T) {
	for _, stage := range []string{"accept", "command", "receipt"} {
		t.Run(stage, func(t *testing.T) {
			ctx := context.Background()
			s, db, peer := incidentFixture(t)
			trigger := "BEFORE INSERT"
			condition := "1"
			if stage != "accept" {
				trigger = "BEFORE UPDATE"
			}
			if stage == "receipt" {
				condition = "json_extract(NEW.evidence,'$.Analysis') IS NOT NULL"
			}
			_, err := db.Exec("CREATE TRIGGER fail_incident " + trigger + " ON maestro_conflict_incidents WHEN " + condition + " BEGIN SELECT RAISE(ABORT,'injected'); END")
			if err != nil {
				t.Fatal(err)
			}
			if err := s.Reconcile(ctx, peer, "p"); err == nil {
				t.Fatal("persistence failure hidden")
			}
			assertIncidentFailedWrite(t, s, peer, stage)
			if _, err := db.Exec("DROP TRIGGER fail_incident"); err != nil {
				t.Fatal(err)
			}
			s, err = OpenConflictIncidents(ctx, db)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.Reconcile(ctx, peer, "p"); err != nil {
				t.Fatal(err)
			}
			item, err := s.Query(ctx, "p", "source")
			if err != nil || item.Analysis == nil {
				t.Fatal(item, err)
			}
		})
	}
}

func assertIncidentFailedWrite(t *testing.T, s *ConflictIncidents, peer *conflictPeer, stage string) {
	t.Helper()
	item, err := s.Query(context.Background(), "p", "source")
	switch stage {
	case "accept":
		if !errors.Is(err, flow.ErrNotFound) {
			t.Fatal(item, err)
		}
	case "command":
		if err != nil || item.Command != nil {
			t.Fatal(item, err)
		}
	case "receipt":
		if err != nil || item.Command == nil || item.Analysis != nil {
			t.Fatal(item, err)
		}
	}
	if stage != "receipt" && peer.requests != 0 {
		t.Fatal("dispatch before durable request")
	}
}

type rejectingConflictPeer struct {
	*conflictPeer
	err error
}

func (p rejectingConflictPeer) RequestConflictAnalysis(context.Context, flow.RequestConflictAnalysisCommand) (flow.ConflictAnalysisReceipt, error) {
	return flow.ConflictAnalysisReceipt{}, p.err
}

func TestConflictIncidentAdmissionRejectionPreservesRequest(t *testing.T) {
	for _, rejection := range []error{flow.ErrConflictAnalysis, flow.ErrRevisionConflict, flow.ErrRuntimeUnavailable} {
		t.Run(rejection.Error(), func(t *testing.T) {
			ctx := context.Background()
			s, _, peer := incidentFixture(t)
			if err := s.Reconcile(ctx, rejectingConflictPeer{peer, rejection}, "p"); !errors.Is(err, rejection) {
				t.Fatal(err)
			}
			before, err := s.Query(ctx, "p", "source")
			if err != nil || before.State != IncidentOpen || before.Command == nil || before.Analysis != nil {
				t.Fatal(before, err)
			}
			peer.revision.Revision++
			if err := s.Reconcile(ctx, rejectingConflictPeer{peer, rejection}, "p"); !errors.Is(err, rejection) {
				t.Fatal(err)
			}
			after, err := s.Query(ctx, "p", "source")
			if err != nil || !reflect.DeepEqual(before, after) {
				t.Fatal(after, err)
			}
		})
	}
}
