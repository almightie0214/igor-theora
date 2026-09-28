package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func selectionFixture(t *testing.T, s *Store, singleAccount bool) (SelectionCommand, ExecutionAuthority) {
	t.Helper()
	ctx := context.Background()
	c := manifestFixture(t, s)
	ids := []AccountID{"account-a", "account-b"}
	if singleAccount {
		ids = ids[:1]
	}
	catalogs := map[AccountID]string{}
	for _, id := range ids {
		catalogs[id] = seedSelectionAccount(t, s, id)
	}
	var material map[string]any
	if err := json.Unmarshal([]byte(c.Crew.content), &material); err != nil {
		t.Fatal(err)
	}
	route := admittedRoute{Provider: "openai", Model: "gpt-4.1-2025-04-14", Protocol: CodexProtocol, Effort: "high"}
	material["Route"] = route
	material["Role"].(map[string]any)["RequiredCapabilities"] = []string{"text", "tool_call"}
	raw, _ := json.Marshal(material)
	var err error
	c.Crew, err = CaptureCrewMaterial(raw, sha256.Sum256(raw))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.PublishRotation(ctx, PolicyCaller{"admin", true}, RotationCommand{Command: "policy", Provider: "openai", Mode: RotationSequential}); err != nil {
		t.Fatal(err)
	}
	m, err := s.Admit(ctx, c)
	if err != nil {
		t.Fatal(err)
	}

	return SelectionCommand{Lane: c.Lane, Run: m.ID, Invocation: "invocation-1", Dispatch: "dispatch-1"}, ExecutionAuthority{}
}

func TestSelectionReplayAndCurrentPolicy(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "selection.sqlite")
	db, s := openJournal(t, path)
	c, _ := selectionFixture(t, s, false)
	first, operation, err := s.SelectCall(ctx, c)
	if err != nil || first.Cursor != 1 || operation.OperationID != first.ID {
		t.Fatalf("crash: %+v %v", first, err)
	}
	assertSelectionOperationStorage(t, s, first.ID)
	db.Close()
	_, s = openJournal(t, path)
	replay, result, err := s.SelectCall(ctx, c)
	if err != nil || !reflect.DeepEqual(first, replay) || result.OperationID == "" {
		t.Fatalf("recovery: %+v %v", replay, err)
	}
	if _, err = s.PublishRotation(ctx, PolicyCaller{"admin", true}, RotationCommand{Command: "update", Provider: "openai", ExpectedRevision: 1, Mode: RotationHeadroom}); err != nil {
		t.Fatal(err)
	}
	c.Invocation = "invocation-2"
	c.Dispatch = "dispatch-2"
	next, _, err := s.SelectCall(ctx, c)
	if err != nil || next.Cursor != 1 || next.Policy.Revision != 2 || next.Policy.Mode != RotationHeadroom {
		t.Fatalf("next: %+v %v", next, err)
	}
	c.Dispatch = "changed"
	if _, _, err = s.SelectCall(ctx, c); !errors.Is(err, ErrConflict) {
		t.Fatalf("changed dispatch: %v", err)
	}
}

func assertSelectionOperationStorage(t *testing.T, s *Store, selection string) {
	t.Helper()
	var current, legacy int
	err := s.db.QueryRow(`SELECT
(SELECT count(*) FROM studio_call_operations WHERE selection=?),
(SELECT count(*) FROM sqlite_schema WHERE type='table' AND name='studio_selection_reservations')`, selection).Scan(&current, &legacy)
	if err != nil || current != 1 || legacy != 0 {
		t.Fatal("call operation was not stored atomically", current, legacy, err)
	}
}

func TestSelectionPolicies(t *testing.T) {
	candidates := []selectionCandidate{
		{account: AccountSnapshot{ID: "b", Spec: AccountSpec{Priority: 1}}, capacity: SelectionCapacity{Available: true, Used: 1, Capacity: 2}},
		{account: AccountSnapshot{ID: "a", Spec: AccountSpec{Priority: 1}}, capacity: SelectionCapacity{Available: true, Used: 2, Capacity: 4}},
	}
	for _, test := range []struct {
		mode     RotationMode
		previous AccountID
		want     AccountID
	}{{RotationContinuity, "b", "b"}, {RotationHeadroom, "", "a"}, {RotationSequential, "", "a"}} {
		t.Run(fmt.Sprint(test.mode), func(t *testing.T) {
			got, _, err := chooseAccount(candidates, test.mode, 0, test.previous)
			if err != nil || got.account.ID != test.want {
				t.Fatalf("choice: %+v %v", got, err)
			}
		})
	}
	candidates[0].capacity.Used = 0
	got, _, err := chooseAccount(candidates, RotationHeadroom, 0, "")
	if err != nil || got.capacity.Used != 0 {
		t.Fatal("headroom", err)
	}
}

func seedSelectionAccount(t *testing.T, s *Store, id AccountID) string {
	t.Helper()
	ctx := context.Background()
	a := AccountSnapshot{ID: id, Revision: 1, AuthGeneration: 1, ConfigurationRevision: 1, Spec: AccountSpec{Provider: "openai", Name: string(id), QuotaGroup: "group", Active: true, Auth: AuthRequired, Concurrency: 2}}
	raw, _ := json.Marshal(a)
	if _, err := s.db.Exec(`INSERT INTO studio_accounts VALUES(?,?,?,?,?)`, id, 1, string(id), raw, raw); err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(codexGrantPayload{Access: "fixture-access", Refresh: "fixture-refresh", RefreshedAt: time.Now().Unix()})
	grant := verifiedGrant{provider: "openai", issuer: CodexProfile().Issuer, subject: string(id), workspace: "workspace", payload: NewCredentialInput(payload)}
	var err error
	a, err = s.activateVerifiedGrant(ctx, grantActivation{Command: "activate-" + string(id), Account: id, ExpectedRevision: 1, AuthGeneration: 1}, grant)
	if errors.Is(err, ErrUnavailable) {
		t.Skip("credential protection unavailable on this platform")
	}
	if err != nil {
		t.Fatal(err)
	}
	window := int64(128000)
	o := CatalogObservation{Revision: "catalog-" + string(id), Profile: CodexProtocol, Scope: ObservationScope{"openai", "oauth", CodexProfile().Endpoint, a.PrincipalRef}, Source: codexModelsSource, ObservedAt: time.Now().UTC(), Binding: &ObservationBinding{Grant: GrantBinding{Account: a.ID, PrincipalRef: a.PrincipalRef, CredentialRevision: a.CredentialRevision, AuthGeneration: a.AuthGeneration}, ConfigurationRevision: a.ConfigurationRevision}, Models: []CatalogModel{{ID: "gpt-4.1-2025-04-14", Efforts: []string{"high"}, Tiers: []string{""}, Capabilities: []Capability{Text, NativeTools}, Context: &CatalogContext{Window: &window}}}}
	if err = s.recordCatalog(ctx, o); err != nil {
		t.Fatal(err)
	}
	return o.Revision
}
