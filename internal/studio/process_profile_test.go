package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func profileApprovalCommand() (ProcessCaller, ApprovalCommand) {
	p := ProcessProfiles()[0]
	caller := ProcessCaller{Project: "p", Principal: "operator", PolicyRevision: "policy-1", Operator: true}
	c := ApprovalCommand{Project: "p", Command: "approve", Approver: caller.Principal, PolicyRevision: caller.PolicyRevision, Profile: p.ID, ProfileRevision: p.Revision, Platform: p.Platform, ScopeDigest: [32]byte{1}, RiskRevision: p.RiskRevision, RiskDigest: p.RiskDigest, ApprovedAt: time.Now().Add(-time.Minute).UTC(), ExpiresAt: time.Now().Add(time.Hour).UTC()}
	return caller, c
}

func TestProcessApprovalRequiresRiskDigest(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "profiles.sqlite"))
	caller, c := profileApprovalCommand()
	c.RiskDigest = [32]byte{}
	if _, err := s.ApproveProcess(context.Background(), caller, c); !errors.Is(err, ErrProcessProfileStale) {
		t.Fatal("accepted approval without exact risk notice digest", err)
	}
}

func TestProcessProfilesExactNotices(t *testing.T) {
	profiles := ProcessProfiles()
	if len(profiles) != 2 {
		t.Fatal("unexpected support expansion")
	}
	for _, p := range profiles {
		if p.Revision != 1 || p.RiskRevision != ProcessRiskRevision || !strings.Contains(p.RiskNotice, "NOT a sandbox") || !strings.Contains(p.RiskNotice, "credentials") || p.Limits == "" || p.Activation == "" {
			t.Fatal("missing risk/limits", p)
		}
		digest := p.RiskDigest
		p.RiskDigest = [32]byte{}
		raw, _ := json.Marshal(p)
		if sha256.Sum256(raw) != digest {
			t.Fatal("notice digest does not bind profile and risks")
		}
	}
	profiles[0].RiskNotice = "sandbox"
	if ProcessProfiles()[0].RiskNotice == "sandbox" {
		t.Fatal("catalog aliases caller memory")
	}
}

func TestProcessApprovalRejectsCallerAndStaleSelection(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "denied.sqlite"))
	caller, c := profileApprovalCommand()
	for name, change := range map[string]func(*ProcessCaller){
		"agent":     func(a *ProcessCaller) { a.Operator = false },
		"project":   func(a *ProcessCaller) { a.Project = "other" },
		"principal": func(a *ProcessCaller) { a.Principal = "agent" },
		"policy":    func(a *ProcessCaller) { a.PolicyRevision = "new-policy" },
		"missing":   func(a *ProcessCaller) { *a = ProcessCaller{} },
	} {
		t.Run(name, func(t *testing.T) {
			a := caller
			change(&a)
			if _, err := s.ApproveProcess(context.Background(), a, c); !errors.Is(err, ErrProcessAuthority) {
				t.Fatal("caller accepted", err)
			}
		})
	}
	for name, change := range map[string]func(*ApprovalCommand){
		"unselected":    func(c *ApprovalCommand) { c.Profile = "" },
		"unsupported":   func(c *ApprovalCommand) { c.Profile = "sandbox" },
		"revision":      func(c *ApprovalCommand) { c.ProfileRevision++ },
		"platform":      func(c *ApprovalCommand) { c.Platform = "darwin/amd64" },
		"risk":          func(c *ApprovalCommand) { c.RiskDigest[0]++ },
		"risk revision": func(c *ApprovalCommand) { c.RiskRevision = "old" },
		"scope":         func(c *ApprovalCommand) { c.ScopeDigest = [32]byte{} },
		"expired":       func(c *ApprovalCommand) { c.ExpiresAt = time.Now().Add(-time.Second) },
		"future":        func(c *ApprovalCommand) { c.ApprovedAt = time.Now().Add(time.Minute) },
	} {
		t.Run(name, func(t *testing.T) {
			bad := c
			change(&bad)
			if _, err := s.ApproveProcess(context.Background(), caller, bad); err == nil {
				t.Fatal("invalid selection accepted")
			}
		})
	}
	var count int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_process_approvals`).Scan(&count); err != nil || count != 0 {
		t.Fatal("rejection wrote approval", count, err)
	}
}

func TestProcessApprovalReconnectAndImmutableManifest(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "reconnect.sqlite")
	db, s := openJournal(t, path)
	admit := manifestFixture(t, s)
	caller, c := profileApprovalCommand()
	c.ScopeDigest = admit.Execution.ScopeDigest
	a, err := s.ApproveProcess(ctx, caller, c)
	if err != nil {
		t.Fatal(err)
	}
	admit.Execution.Profile, admit.Execution.Platform = c.Profile, c.Platform
	admit.Execution.Revision, admit.Execution.ApprovalID = c.ProfileRevision, a.ID
	m, err := s.Admit(ctx, admit)
	if err != nil || !reflect.DeepEqual(m.Admission.Approval, &a) {
		t.Fatal("exact approval not pinned", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	_, s = openJournal(t, path)
	again, err := s.ApproveProcess(ctx, caller, c)
	if err != nil || !reflect.DeepEqual(again, a) {
		t.Fatal("reconnect changed receipt", err)
	}
	changed := c
	changed.ExpiresAt = changed.ExpiresAt.Add(time.Hour)
	if _, err := s.ApproveProcess(ctx, caller, changed); !errors.Is(err, ErrConflict) {
		t.Fatal("same command extended approval", err)
	}
	checkProcessRevocation(t, s, caller, c, a)
	if _, err := s.Admit(ctx, admit); err == nil {
		t.Fatal("revoked approval admitted")
	}
	got, err := s.Manifest(ctx, admit.Lane, m.ID)
	if err != nil || !reflect.DeepEqual(got, m) {
		t.Fatal("revocation rewrote Run", err)
	}
	again, err = s.ApproveProcess(ctx, caller, c)
	if err != nil || !reflect.DeepEqual(again, a) {
		t.Fatal("replay after revoke changed history", err)
	}
}

func checkProcessRevocation(t *testing.T, s *Store, caller ProcessCaller, c ApprovalCommand, a ProcessApproval) {
	t.Helper()
	ctx := context.Background()
	for _, bad := range []ProcessCaller{{}, {Project: "other", Principal: caller.Principal, PolicyRevision: caller.PolicyRevision, Operator: true}} {
		if err := s.RevokeProcess(ctx, bad, c.Project, a.ID, "revoke"); !errors.Is(err, ErrProcessAuthority) {
			t.Fatal("unauthorized revoke", err)
		}
		if _, err := s.ProcessApprovalByCommand(ctx, bad, c.Project, c.Command); !errors.Is(err, ErrProcessAuthority) {
			t.Fatal("unauthorized query", err)
		}
	}
	for range 2 {
		if err := s.RevokeProcess(ctx, caller, c.Project, a.ID, "revoke"); err != nil {
			t.Fatal(err)
		}
	}
	caller.PolicyRevision = "current-policy-2"
	status, err := s.ProcessApprovalByCommand(ctx, caller, c.Project, c.Command)
	if err != nil || !reflect.DeepEqual(status.Approval, a) || len(status.Revocations) != 1 || !status.PolicyStale || status.Expired {
		t.Fatal("query lost approval/revocation evidence", status, err)
	}
	if status.Revocations[0].Command != "revoke" || status.Revocations[0].Approver != caller.Principal {
		t.Fatal("lost revocation identity")
	}
}
