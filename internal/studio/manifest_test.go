package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
)

func manifestFixture(t *testing.T, s *Store) AdmissionCommand {
	t.Helper()
	ctx := context.Background()
	cs, err := crew.OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	role := crew.RoleReviewer
	c := crew.PublishCommand{Project: "p", Command: "config", SchemaVersion: crew.ConfigSchemaVersion,
		Registry:  crew.Registry{Roles: crew.DefaultRoles(), Agents: []crew.Agent{{ID: "a", Role: role}}, Profiles: []crew.AgentProfile{{ID: "profile", Agent: "a", Role: role, Output: crew.OutputReview, Tendency: crew.TendencyDeep}}},
		Contracts: []crew.RoleContract{{Role: role, Repository: t.TempDir(), Path: "roles/reviewer/agent.md", Content: "review", Digest: sha256.Sum256([]byte("review"))}},
		Routes:    []crew.RoleRoutePreference{{Role: role, Provider: "fixture", Model: "fixture", Protocol: "fixture-protocol", Effort: "high", LocalReserveTokens: 16000, CatalogRevisions: map[crew.AccountID]string{"account": "catalog"}, FixedAccount: "account", Policy: crew.RoutePolicyReference{ID: "policy", Revision: "1"}}},
		Materials: []crew.ProfileMaterial{{Profile: "profile"}}}
	rev, err := cs.Publish(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := cs.Resolve(ctx, crew.ResolveRequest{Project: "p", Revision: rev.Revision, ConfigDigest: rev.Digest, Profile: "profile"})
	if err != nil {
		t.Fatal(err)
	}
	room, err := s.CreateRoom(ctx, "p", "room")
	if err != nil {
		t.Fatal(err)
	}
	lane, err := s.CreateLane(ctx, room, "a", fmt.Sprintf("%x", snap.Material().Contract.Digest), "lane")
	if err != nil {
		t.Fatal(err)
	}
	material, err := json.Marshal(snap.Material())
	if err != nil {
		t.Fatal(err)
	}
	captured, err := CaptureCrewMaterial(material, snap.Digest())
	if err != nil {
		t.Fatal(err)
	}
	requestBytes, err := json.Marshal(flow.ExecutionRequest{Project: "p", Goal: "g", Task: "t", Node: "n", RunID: "node-run", Epoch: 1, ClaimToken: "claim", ExecutorKey: "review", Inputs: map[string]flow.ArtifactBinding{}})
	if err != nil {
		t.Fatal(err)
	}
	var request NodeRunRequest
	if err = json.Unmarshal(requestBytes, &request); err != nil {
		t.Fatal(err)
	}
	request.Material = &TaskMaterial{GoalObjective: "fixture goal", TaskObjective: "fixture task", Node: json.RawMessage(`{"ID":"n"}`), Inputs: map[string]InputMaterial{}}
	return AdmissionCommand{Lane: lane, Origin: ExecutionOrigin{Kind: OriginNodeRun, NodeRun: &request}, Crew: captured, Execution: ExecutionScope{Workspace: "workspace", ScopeDigest: sha256.Sum256([]byte("scope"))}, ContextView: "view-1", Budget: BudgetSnapshot{Source: "project-policy/1"}}
}

func TestManifestImmutableReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "manifest.sqlite")
	db, s := openJournal(t, path)
	c := manifestFixture(t, s)
	first, err := s.Admit(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.Admit(ctx, c)
	if err != nil || !reflect.DeepEqual(first, again) {
		t.Fatal("replay", err)
	}
	c.Origin.NodeRun.ClaimToken = "changed"
	if _, err = s.Admit(ctx, c); !errors.Is(err, ErrConflict) {
		t.Fatal("changed claim", err)
	}
	first.Admission.Budget.Source = "mutated"
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	_, s = openJournal(t, path)
	got, err := s.Manifest(ctx, c.Lane, first.ID)
	if err != nil || got.Admission.Budget.Source != "project-policy/1" || got.Admission.Origin.NodeRun.ClaimToken != "claim" || got.Admission.Budget.MaxSteps != nil {
		t.Fatal("immutable reopen", got, err)
	}
	bad := c.Lane
	bad.Agent = "other"
	if _, err = s.Manifest(ctx, bad, first.ID); err == nil {
		t.Fatal("scope leak")
	}
}

func TestManifestConcurrentReplay(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "concurrent.sqlite"))
	c := manifestFixture(t, s)
	var wg sync.WaitGroup
	ids := make(chan AgentRunID, 8)
	for range 8 {
		wg.Go(func() {
			m, err := s.Admit(context.Background(), c)
			if err != nil {
				t.Error(err)
				return
			}
			ids <- m.ID
		})
	}
	wg.Wait()
	close(ids)
	var first AgentRunID
	for id := range ids {
		if first == "" {
			first = id
		}
		if id != first {
			t.Error("duplicate run")
		}
	}
}

func TestManifestEvidenceSeparate(t *testing.T) {
	ctx := context.Background()
	db, s := openJournal(t, filepath.Join(t.TempDir(), "evidence.sqlite"))
	c := manifestFixture(t, s)
	m, err := s.Admit(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	e := EvidenceCommand{Lane: c.Lane, Run: m.ID, Command: "usage", Kind: EvidenceUsage, Invocation: "invocation-1", Reference: "usage/1", Digest: sha256.Sum256([]byte("usage"))}
	first, err := s.AppendEvidence(ctx, e)
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.AppendEvidence(ctx, e)
	if err != nil || first != again {
		t.Fatal("replay", err)
	}
	e.Reference = "changed"
	if _, err = s.AppendEvidence(ctx, e); !errors.Is(err, ErrConflict) {
		t.Fatal("conflict", err)
	}
	page, err := s.QueryEvidence(ctx, c.Lane, m.ID, 0, 10)
	if err != nil || !reflect.DeepEqual(page, []ExecutionEvidence{first}) {
		t.Fatal(page, err)
	}
	got, err := s.Manifest(ctx, c.Lane, m.ID)
	if err != nil || !reflect.DeepEqual(got, m) {
		t.Fatal("evidence rewrote admission", err)
	}
	for _, table := range []string{"studio_runs", "studio_run_evidence"} {
		for _, op := range []string{"UPDATE " + table + " SET run_id=run_id", "DELETE FROM " + table} {
			if _, err = db.Exec(op); err == nil {
				t.Fatal("mutable table", table)
			}
		}
	}
}
