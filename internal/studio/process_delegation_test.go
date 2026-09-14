package studio

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func delegationFixture(t *testing.T) (*Store, ProcessCaller, ProcessDelegationCommand, DelegatedProcessRequest) {
	t.Helper()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "delegation.sqlite"))
	admission := manifestFixture(t, s)
	caller, approval := profileApprovalCommand()
	root := t.TempDir()
	scope := ProcessDelegationScope{Goal: "g", Task: "t", IntentDigest: [32]byte{1}, GitRepository: t.TempDir(), WorktreeRoot: root, ScratchRoot: root, GoExecutable: filepath.Join(root, "go.exe"), IntegrationGitTarget: IntegrationGitTarget{RepositoryRefKey: "target", Identity: "pinned"}, Kinds: []string{"gate"}}
	approval.ScopeDigest = ProcessDelegationScopeDigest(scope)
	execution := ExecutionScope{Workspace: root, Scratch: root, Profile: approval.Profile, Platform: approval.Platform, Revision: approval.ProfileRevision}
	gate := StructuralGateCommand{Workspace: WorktreeReceipt{Origin: WorktreeOrigin{Project: "p", Goal: "g", Task: "t"}, GitRepository: scope.GitRepository, Path: root}, Execution: execution, GoExecutable: scope.GoExecutable}
	gate.Execution.ScopeDigest = StructuralGateScopeDigest(gate)
	request := DelegatedProcessRequest{Project: "p", Command: "candidate-1", PolicyRevision: caller.PolicyRevision, Kind: "gate", Run: "gate-run", Scope: scope, Execution: gate.Execution, Gate: &gate, Crew: fixTestCrew(t, admission.Crew, "implementer")}
	return s, caller, ProcessDelegationCommand{ApprovalCommand: approval, Scope: scope}, request
}

func delegationCurrent(context.Context) error { return nil }

func TestProcessDelegationCandidatesReplayAndRevoke(t *testing.T) {
	s, caller, command, request := delegationFixture(t)
	ctx := context.Background()
	grant, err := s.DelegateProcess(ctx, caller, command)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := s.DelegateProcess(ctx, caller, command)
	if err != nil || !reflect.DeepEqual(grant, replay) {
		t.Fatal("grant replay", err)
	}
	first, err := s.AuthorizeDelegatedProcess(ctx, request, delegationCurrent)
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.AuthorizeDelegatedProcess(ctx, request, delegationCurrent)
	if err != nil || first != again {
		t.Fatal("derived replay", err)
	}
	request.Command, request.Run = "candidate-2", "gate-run-2"
	second, err := s.AuthorizeDelegatedProcess(ctx, request, delegationCurrent)
	if err != nil || second.ID == first.ID || second.Payload.DelegationID != grant.ID {
		t.Fatal("future candidate", err)
	}
	if err = s.RevokeProcessDelegation(ctx, caller, "p", grant.ID, "revoke"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.AuthorizeDelegatedProcess(ctx, request, delegationCurrent); !errors.Is(err, ErrDelegationUnavailable) {
		t.Fatal("revoked derivation", err)
	}
	request.Execution.ApprovalID = first.ID
	err = s.transaction(ctx, func(tx *sql.Tx) error { _, e := loadAdmissionApproval(ctx, tx, "p", request.Execution); return e })
	if err == nil {
		t.Fatal("revoked parent admitted child")
	}
	replay, err = s.DelegateProcess(ctx, caller, command)
	if err != nil || replay.ID != grant.ID {
		t.Fatal("revoked command replay renewed grant", err)
	}
}

func TestProcessDelegationAuthorityBoundaries(t *testing.T) {
	s, caller, command, request := delegationFixture(t)
	ctx := context.Background()
	operator := caller
	operator.Operator = false
	if _, err := s.DelegateProcess(ctx, operator, command); !errors.Is(err, ErrProcessAuthority) {
		t.Fatal("nonoperator grant", err)
	}
	grant, err := s.DelegateProcess(ctx, caller, command)
	if err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*DelegatedProcessRequest){
		"intent": func(c *DelegatedProcessRequest) { c.Scope.IntentDigest = [32]byte{9} },
		"task":   func(c *DelegatedProcessRequest) { c.Scope.Task = "other" },
		"scratch": func(c *DelegatedProcessRequest) {
			c.Execution.Scratch = t.TempDir()
			c.Gate.Execution = c.Execution
			c.Execution.ScopeDigest = StructuralGateScopeDigest(*c.Gate)
			c.Gate.Execution = c.Execution
		},
		"go executable": func(c *DelegatedProcessRequest) {
			c.Gate.GoExecutable = filepath.Join(t.TempDir(), "evil.exe")
			c.Execution.ScopeDigest = StructuralGateScopeDigest(*c.Gate)
			c.Gate.Execution = c.Execution
		},
		"repository": func(c *DelegatedProcessRequest) {
			c.Gate.Workspace.GitRepository = t.TempDir()
			c.Execution.ScopeDigest = StructuralGateScopeDigest(*c.Gate)
			c.Gate.Execution = c.Execution
		},
		"reviewer":     func(c *DelegatedProcessRequest) { c.Crew = fixTestCrew(t, c.Crew, "reviewer") },
		"process tool": func(c *DelegatedProcessRequest) { c.Kind = "process"; c.Gate = nil },
	} {
		t.Run(name, func(t *testing.T) {
			changed, gate := request, *request.Gate
			changed.Gate = &gate
			mutate(&changed)
			if _, err := s.AuthorizeDelegatedProcess(ctx, changed, delegationCurrent); err == nil {
				t.Fatal("unauthorized derivation")
			}
		})
	}
	if _, err = s.AuthorizeDelegatedProcess(ctx, request, nil); !errors.Is(err, ErrProcessAuthority) {
		t.Fatal("missing current authority", err)
	}
	if _, err = s.AuthorizeDelegatedProcess(ctx, request, func(context.Context) error { return ErrConflict }); !errors.Is(err, ErrConflict) {
		t.Fatal("lost claim", err)
	}
	child, err := s.AuthorizeDelegatedProcess(ctx, request, delegationCurrent)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.ApproveProcess(ctx, caller, child.Payload); !errors.Is(err, ErrProcessAuthority) {
		t.Fatal("forged delegated direct approval", err)
	}
	if child.Payload.DelegationID != grant.ID {
		t.Fatal("wrong parent")
	}
	admission := AdmissionSnapshot{Origin: ExecutionOrigin{Kind: OriginNodeRun, NodeRun: &NodeRunRequest{Goal: "g", Task: "t"}}, CrewDigest: request.Crew.digest}
	if err = validateAgentDelegatedApproval(&child, admission); !errors.Is(err, ErrProcessAuthority) {
		t.Fatal("gate approval admitted process Agent", err)
	}
	child.Payload.Binding.Kind = "process"
	admission.Origin.NodeRun.RunID = "different-run"
	if err = validateAgentDelegatedApproval(&child, admission); !errors.Is(err, ErrProcessAuthority) {
		t.Fatal("another attempt reused delegated approval", err)
	}
	admission.Origin.NodeRun.RunID = child.Payload.Binding.Run
	if err = validateAgentDelegatedApproval(&child, admission); err != nil {
		t.Fatal("exact run rejected", err)
	}
}

func TestProcessDelegationSupersessionExpiryAndReopen(t *testing.T) {
	s, caller, command, request := delegationFixture(t)
	ctx := context.Background()
	grant, err := s.DelegateProcess(ctx, caller, command)
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.AuthorizeDelegatedProcess(ctx, request, delegationCurrent)
	if err != nil {
		t.Fatal(err)
	}
	command.Command = "replacement"
	if _, err = s.DelegateProcess(ctx, caller, command); !errors.Is(err, ErrConflict) {
		t.Fatal("missing expected head", err)
	}
	command.Expected = grant.ID
	command.ExpiresAt = time.Now().Add(time.Hour)
	replacement, err := s.DelegateProcess(ctx, caller, command)
	if err != nil {
		t.Fatal(err)
	}
	request.Execution.ApprovalID = first.ID
	err = s.transaction(ctx, func(tx *sql.Tx) error { _, e := loadAdmissionApproval(ctx, tx, "p", request.Execution); return e })
	if err == nil {
		t.Fatal("superseded child admitted")
	}
	reopened, err := OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	status, err := reopened.ProcessDelegationByCommand(ctx, caller, "p", "approve")
	if err != nil || !status.Superseded {
		t.Fatal("history lost", err)
	}
	current, err := reopened.CurrentProcessDelegation(ctx, "p", "g", "t")
	if err != nil || current.ID != replacement.ID {
		t.Fatal("head lost", err)
	}
	current.Payload.ExpiresAt = time.Now().Add(-time.Second)
	err = s.transaction(ctx, func(tx *sql.Tx) error { return activeDelegation(ctx, tx, current, caller.PolicyRevision) })
	if err == nil {
		t.Fatal("expired parent active")
	}
}
