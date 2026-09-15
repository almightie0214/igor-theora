package studio

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStructuralGateExitClassification(t *testing.T) {
	requireStructuralGateCheckerExecution(t)
	for _, tc := range []struct {
		name, source string
		want         StructuralGateOutcome
	}{
		{"hard", strings.ReplaceAll(strings.ReplaceAll(gateFixtureSource, `"blocking_findings":0`, `"blocking_findings":1`), `"severity":"soft"`, `"severity":"hard"`) + "", StructuralGateViolation},
		{"incomplete", strings.ReplaceAll(gateFixtureSource, `"complete":true`, `"complete":false`), StructuralGateOperationalFailure},
		{"malformed", "package main\nimport \"fmt\"\nfunc main(){fmt.Println(\"not JSON\")}\n", StructuralGateOperationalFailure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "hard" {
				tc.source = strings.ReplaceAll(tc.source, `"soft_warnings":1`, `"soft_warnings":0`)
				tc.source = strings.Replace(tc.source, "\n}\n", "\n os.Exit(1)\n}\n", 1)
			}
			s, c, authority := structuralGateFixture(t, tc.source)
			ref, err := s.ExecuteStructuralGate(context.Background(), c, authority)
			if err != nil {
				t.Fatal(err)
			}
			a, err := ReadStructuralGate(ref)
			if err != nil || a.Outcome != tc.want {
				t.Fatalf("outcome: %+v %v", a, err)
			}
		})
	}
}

func TestStructuralGateRejectsMutationBeforeCheck(t *testing.T) {
	requireStructuralGateCheckerExecution(t)
	s, c, authority := structuralGateFixture(t, gateFixtureSource)
	calls := 0
	authority.Current = func(context.Context, ProcessApproval) error {
		calls++
		if calls == 3 {
			candidateWrite(t, c.Workspace.Path, "source.txt", "changed after build")
		}
		return nil
	}
	ref, err := s.ExecuteStructuralGate(context.Background(), c, authority)
	if err != nil {
		t.Fatal(err)
	}
	a, err := ReadStructuralGate(ref)
	if err != nil || a.Outcome != StructuralGateOperationalFailure || a.Check.Activated || !a.Build.Exited {
		t.Fatalf("mutated candidate ran: %+v %v", a, err)
	}
}

func TestStructuralGateAdmissionAndCrashSlot(t *testing.T) {
	s, c, authority := structuralGateFixture(t, gateFixtureSource)
	deny := authority
	deny.Current = func(context.Context, ProcessApproval) error { return errors.New("authority denied") }
	if _, err := s.ExecuteStructuralGate(context.Background(), c, deny); err == nil {
		t.Fatal("authority bypass")
	}
	if _, err := os.Stat(filepath.Join(c.Execution.Scratch, "structural-gate")); !os.IsNotExist(err) {
		t.Fatal("denial created intent")
	}
	bad := c
	bad.Execution.ApprovalID = "missing"
	if _, err := s.ExecuteStructuralGate(context.Background(), bad, authority); err == nil {
		t.Fatal("missing approval accepted")
	}
	bad = c
	bad.Execution.Profile = "sandbox"
	if _, err := s.ExecuteStructuralGate(context.Background(), bad, authority); err == nil {
		t.Fatal("profile fallback")
	}
	if err := os.Mkdir(filepath.Join(c.Execution.Scratch, "structural-gate"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ExecuteStructuralGate(context.Background(), c, authority); err == nil {
		t.Fatal("crashed slot replayed")
	}
}

func TestStructuralGateAllowsReservedRepositoryScratch(t *testing.T) {
	requireStructuralGateCheckerExecution(t)
	s, c, authority := structuralGateFixture(t, gateFixtureSource)
	scratch := filepath.Join(c.Workspace.GitRepository, ".theora", "scratch", "gate-run")
	if err := os.MkdirAll(scratch, 0700); err != nil {
		t.Fatal(err)
	}
	c.Execution.Scratch, c.Execution.ApprovalID = scratch, ""
	c.Execution.ScopeDigest = StructuralGateScopeDigest(c)
	approval, err := approveProcessFixture(s, context.Background(), ApprovalCommand{Project: c.Workspace.Origin.Project, Command: "reserved-scratch-gate", Approver: "operator", PolicyRevision: "policy", Profile: c.Execution.Profile, Platform: c.Execution.Platform, ScopeDigest: c.Execution.ScopeDigest, ApprovedAt: time.Now().Add(-time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	c.Execution.ApprovalID = approval.ID
	ref, err := s.ExecuteStructuralGate(context.Background(), c, authority)
	if err != nil {
		t.Fatal(err)
	}
	gate, err := ReadStructuralGate(ref)
	if err != nil || gate.Outcome != StructuralGatePass {
		t.Fatalf("reserved scratch gate: %+v %v", gate, err)
	}
}

func TestReservedRepositoryScratchScope(t *testing.T) {
	repository := t.TempDir()
	for _, test := range []struct {
		path string
		want bool
	}{
		{filepath.Join(repository, ".theora", "scratch", "task"), true},
		{filepath.Join(repository, ".theora", "scratch"), false},
		{filepath.Join(repository, ".theora", "worktrees", "task"), false},
		{filepath.Join(repository, "docs", "scratch"), false},
		{filepath.Join(filepath.Dir(repository), "scratch", "task"), false},
	} {
		if got := reservedRepositoryScratch(repository, test.path); got != test.want {
			t.Fatalf("reserved scratch %q: got %v want %v", test.path, got, test.want)
		}
	}
}

func TestStructuralGateCandidateMutationDuringCheck(t *testing.T) {
	requireStructuralGateCheckerExecution(t)
	source := strings.Replace(gateFixtureSource, "func main() {", "func main() {\n os.WriteFile(\"source.txt\", []byte(\"mutation\"), 0600)", 1)
	s, c, authority := structuralGateFixture(t, source)
	ref, err := s.ExecuteStructuralGate(context.Background(), c, authority)
	if err != nil {
		t.Fatal(err)
	}
	a, err := ReadStructuralGate(ref)
	if err != nil || a.Outcome != StructuralGateOperationalFailure || !a.Check.Exited {
		t.Fatalf("mutation accepted: %+v %v", a, err)
	}
	if err := os.WriteFile(ref.Path, []byte("{}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadStructuralGate(ref); err == nil {
		t.Fatal("changed evidence accepted")
	}
}

func TestStructuralGateRevocationBetweenBuildAndCheck(t *testing.T) {
	requireStructuralGateCheckerExecution(t)
	s, c, authority := structuralGateFixture(t, gateFixtureSource)
	calls := 0
	authority.Current = func(ctx context.Context, a ProcessApproval) error {
		calls++
		if calls == 2 {
			return revokeProcessFixture(s, ctx, a.Payload.Project, a.ID, "revoke", "operator")
		}
		return nil
	}
	ref, err := s.ExecuteStructuralGate(context.Background(), c, authority)
	if err != nil {
		t.Fatal(err)
	}
	a, err := ReadStructuralGate(ref)
	if err != nil || a.Outcome != StructuralGateOperationalFailure || a.Check.Activated {
		t.Fatalf("revoked checker ran: %+v %v", a, err)
	}
}
