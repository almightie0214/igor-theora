package incident

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	_ "modernc.org/sqlite"
)

// The peer retains accepted commands across client restarts, like Flow's durable
// admission. Dropping a response must not cause Maestro to refresh its revision.
type conflictPeer struct {
	mu           sync.Mutex
	n            flow.IntegrationConflictNotification
	revision     flow.GraphRevision
	command      *flow.RequestConflictAnalysisCommand
	receipt      flow.ConflictAnalysisReceipt
	observation  flow.ConflictAnalysisQuery
	loseResponse bool
	requests     int
}

func (p *conflictPeer) QueryIntegrationConflicts(context.Context, flow.ProjectKey, bool) ([]flow.IntegrationConflictNotification, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return []flow.IntegrationConflictNotification{p.n}, nil
}

func (p *conflictPeer) QueryBundle(context.Context, flow.ProjectKey, flow.GoalID, uint64) (flow.GoalBundle, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return flow.GoalBundle{Project: p.n.Project, ID: p.n.Goal, Tasks: []flow.Task{{ID: p.n.Task, Graph: flow.ExecutionGraph{Revision: p.revision, Development: &flow.DevelopmentGraphTemplate{IntegrationGitTargetKey: p.n.IntegrationGitTargetKey, ConflictAnalysis: &flow.ConflictAnalysisPolicy{BudgetReference: "policy"}}}}}}, nil
}

func (p *conflictPeer) RequestConflictAnalysis(_ context.Context, c flow.RequestConflictAnalysisCommand) (flow.ConflictAnalysisReceipt, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.requests++
	if p.command != nil && *p.command != c {
		return flow.ConflictAnalysisReceipt{}, flow.ErrIdempotencyConflict
	}
	p.command = &c
	p.receipt = flow.ConflictAnalysisReceipt{Notification: c.Notification, Node: "analysis", Revision: flow.GraphRevision{ID: "graph", Revision: 3}}
	p.n.Receipt = &flow.IntegrationConflictReceipt{Identity: c.Notification, Incident: c.Incident, Revision: c.SourceRevision}
	p.revision.Revision++
	p.observation.Receipt = p.receipt
	if p.loseResponse {
		p.loseResponse = false
		return flow.ConflictAnalysisReceipt{}, errors.New("response lost after commit")
	}
	return p.receipt, nil
}

func (p *conflictPeer) QueryConflictAnalysis(context.Context, flow.ProjectKey, string) (flow.ConflictAnalysisQuery, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.observation, nil
}

func incidentFixture(t *testing.T) (*ConflictIncidents, *sql.DB, *conflictPeer) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "maestro.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s, err := OpenConflictIncidents(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	n := flow.IntegrationConflictNotification{Identity: "source", Project: "p", Goal: "g", Task: "t", Node: "prepare", RunID: "run", ResultID: "result", Revision: flow.GraphRevision{ID: "graph", Revision: 2}, EffectState: "settled"}
	return s, db, &conflictPeer{n: n, revision: n.Revision}
}

func TestConflictIncidentCurrentContractIdentity(t *testing.T) {
	ctx := context.Background()
	s, _, peer := incidentFixture(t)
	if err := s.Reconcile(ctx, peer, "p"); err != nil {
		t.Fatal(err)
	}
	item, err := s.Query(ctx, "p", "source")
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte(`["maestro_conflict","p","source"]`))
	want := fmt.Sprintf("conflict/%x", digest)
	if item.Identity != want {
		t.Errorf("incident identity = %q, want %q", item.Identity, want)
	}
	if item.Command == nil {
		t.Fatal("missing sealed command")
	}
	if item.Command.Incident != want || item.Command.CommandID != want+"/analysis" {
		t.Fatalf("unexpected command identity: %+v", item.Command)
	}
}

func TestConflictIncidentLostResponseReopen(t *testing.T) {
	ctx := context.Background()
	s, db, peer := incidentFixture(t)
	peer.loseResponse = true
	if err := s.Reconcile(ctx, peer, "p"); err == nil {
		t.Fatal("lost response hidden")
	}
	before, err := s.Query(ctx, "p", "source")
	if err != nil || before.Command == nil || before.Analysis != nil {
		t.Fatal(before, err)
	}
	s, db = reopenIncidentDatabase(t, db)
	if err := s.Reconcile(ctx, peer, "p"); err != nil {
		t.Fatal(err)
	}
	after, err := s.Query(ctx, "p", "source")
	if err != nil || after.Identity != before.Identity || !reflect.DeepEqual(after.Command, before.Command) || after.Analysis == nil || after.State != IncidentInvestigating {
		t.Fatal(after, err)
	}
	if err := s.Reconcile(ctx, peer, "p"); err != nil {
		t.Fatal(err)
	}
	if peer.requests != 2 {
		t.Fatalf("sealed admission was requested again: %d", peer.requests)
	}
	assertSingleIncident(t, db)
}

func reopenIncidentDatabase(t *testing.T, db *sql.DB) (*ConflictIncidents, *sql.DB) {
	t.Helper()
	var sequence int
	var name, path string
	if err := db.QueryRow("PRAGMA database_list").Scan(&sequence, &name, &path); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s, err := OpenConflictIncidents(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	return s, db
}

func assertSingleIncident(t *testing.T, db *sql.DB) {
	t.Helper()
	var count int
	if err := db.QueryRow("SELECT count(*) FROM maestro_conflict_incidents").Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
}
