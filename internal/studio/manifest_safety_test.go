package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/crew"
)

func TestProcessApprovalAdmission(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "approval.sqlite")
	db, s := openJournal(t, path)
	c := manifestFixture(t, s)
	approval := ApprovalCommand{Project: "p", Command: "approve", Approver: "operator", PolicyRevision: "1", Profile: "trusted-local-windows", ProfileRevision: 1, Platform: "windows/amd64", ScopeDigest: c.Execution.ScopeDigest, RiskRevision: ProcessRiskRevision, ApprovedAt: time.Now().Add(-time.Minute), ExpiresAt: time.Now().Add(time.Hour)}
	receipt, err := approveProcessFixture(s, ctx, approval)
	if err != nil {
		t.Fatal(err)
	}
	again, err := approveProcessFixture(s, ctx, approval)
	if err != nil || !reflect.DeepEqual(receipt, again) {
		t.Fatal("approval replay", err)
	}
	approval.ExpiresAt = approval.ExpiresAt.Add(time.Hour)
	if _, err = approveProcessFixture(s, ctx, approval); !errors.Is(err, ErrConflict) {
		t.Fatal("extended replay", err)
	}
	c.Execution.Profile = receipt.Payload.Profile
	c.Execution.Revision = 1
	c.Execution.Platform = receipt.Payload.Platform
	c.Execution.ApprovalID = receipt.ID
	for _, change := range []func(*AdmissionCommand){
		func(c *AdmissionCommand) { c.Execution.ApprovalID = "missing" },
		func(c *AdmissionCommand) { c.Execution.ScopeDigest = sha256.Sum256([]byte("different")) },
		func(c *AdmissionCommand) { c.Execution.Revision = 2 },
		func(c *AdmissionCommand) { c.Execution.Platform = "linux/amd64" },
		func(c *AdmissionCommand) { c.Execution.Profile = "sandbox" },
	} {
		bad := c
		change(&bad)
		if _, err = s.Admit(ctx, bad); err == nil {
			t.Fatal("accepted bad approval binding")
		}
	}
	m, err := s.Admit(ctx, c)
	if err != nil || !reflect.DeepEqual(m.Admission.Approval, &receipt) {
		t.Fatal("approval snapshot", err)
	}
	if err = revokeProcessFixture(s, ctx, "p", receipt.ID, "revoke", "operator"); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	_, s = openJournal(t, path)
	if _, err = s.Admit(ctx, c); err == nil {
		t.Fatal("revoked admission")
	}
	got, err := s.Manifest(ctx, c.Lane, m.ID)
	if err != nil || !reflect.DeepEqual(m, got) {
		t.Fatal("revocation rewrote manifest", err)
	}
}

func TestAdmissionRejectsInvalidAndPinsConfig(t *testing.T) {
	ctx := context.Background()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "config.sqlite"))
	c := manifestFixture(t, s)
	for _, change := range []func(*AdmissionCommand){
		func(c *AdmissionCommand) { c.Origin.Kind = OriginRoom },
		func(c *AdmissionCommand) { c.Origin.Room = &RoomRequestOrigin{RequestID: "room"} },
		func(c *AdmissionCommand) { c.Crew = CrewMaterial{} },
		func(c *AdmissionCommand) { c.Budget.InputTokens = &BudgetLimit{Value: 50} },
		func(c *AdmissionCommand) { c.Execution.ScopeDigest = [32]byte{} },
	} {
		bad := c
		change(&bad)
		if _, err := s.Admit(ctx, bad); err == nil {
			t.Fatal("accepted invalid admission")
		}
	}
	c.Budget.InputTokens = &BudgetLimit{Value: 0, Source: "policy", Principal: "operator", Reason: "probe"}
	m, err := s.Admit(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := crew.OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	old, err := cs.Query(ctx, "p", 1)
	if err != nil {
		t.Fatal(err)
	}
	old.Routes[0].Model = "new-model"
	_, err = cs.Publish(ctx, crew.PublishCommand{Project: "p", Command: "new-config", ExpectedRevision: 1, SchemaVersion: crew.ConfigSchemaVersion, Registry: old.Registry, Contracts: old.Contracts, Routes: old.Routes, Materials: old.Materials})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Manifest(ctx, c.Lane, m.ID)
	if err != nil || !reflect.DeepEqual(m, got) || got.Admission.Budget.InputTokens.Value != 0 {
		t.Fatal("config drift", err)
	}
}

func TestManifestRejectsIncompatibleSchemaWithoutMutation(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`CREATE TABLE studio_schema(singleton INTEGER PRIMARY KEY,version INTEGER NOT NULL); INSERT INTO studio_schema VALUES(1,1);` + schemaSQL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = OpenStore(ctx, db); err == nil {
		t.Fatal("incompatible schema opened")
	}
	var version, added int
	if err = db.QueryRow(`SELECT version FROM studio_schema`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name='studio_runs'`).Scan(&added); err != nil {
		t.Fatal(err)
	}
	if version != 1 || added != 0 {
		t.Fatal("incompatible database changed")
	}
}
