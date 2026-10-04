package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
)

type StructuralGateOutcome string

const (
	StructuralGatePass               StructuralGateOutcome = "pass"
	StructuralGateViolation          StructuralGateOutcome = "hard_violation"
	StructuralGateOperationalFailure StructuralGateOutcome = "operational_failure"
)

type StructuralGateCommand struct {
	Candidate    CandidateReference
	Workspace    WorktreeReceipt
	Execution    ExecutionScope
	GoExecutable string
}

// StructuralGateAuthority is trusted internal-executor composition, not an Agent
// Tool grant. Current verifies live Project authority for build AND validation;
// Lease holds exclusive candidate/scratch ownership until effect reconciliation.
// This API does not grant a read-only Reviewer permission to run local processes.
type StructuralGateAuthority struct {
	Lease   WorktreeLeasePort
	Current func(context.Context, ProcessApproval) error
}

type StructuralGateArtifact struct {
	Candidate          CandidateReference
	Head, Commit, Tree string
	Command            StructuralGateCommand
	Approval           ProcessApproval
	Outcome            StructuralGateOutcome
	Build, Check       processReceipt
	BinaryDigest       [32]byte
	PolicyDigest       string
	SoftWarnings       int
	Error              string
	Cancelled          bool // Original execution cancellation, distinct from timeout.
}

type StructuralGateReference struct {
	Path   string
	Digest [32]byte
}

// StructuralGateScopeDigest binds the capability to the exact candidate, checkout,
// toolchain, scratch and profile. ApprovalID/digest are excluded to avoid recursion.
func StructuralGateScopeDigest(c StructuralGateCommand) [32]byte {
	c.Execution.ApprovalID = ""
	c.Execution.ScopeDigest = [32]byte{}
	data, _ := json.Marshal(c)
	return sha256.Sum256(data)
}

// ExecuteStructuralGate builds only the checker in M, into a create-only task tmp
// slot, then direct-runs that exact binary. An existing slot (including a crashed
// intent) is never replayed or cleaned automatically. The caller retains evidence
// and quarantines unknown effects; no Flow state or published ref is written.
// Trusted-local is NOT hostile-code filesystem isolation. The lease/operator must
// prevent concurrent mutation, and approve repository code and the local toolchain.
func (s *Store) ExecuteStructuralGate(ctx context.Context, c StructuralGateCommand, authority StructuralGateAuthority) (StructuralGateReference, error) {
	slot := filepath.Join(c.Execution.Scratch, "structural-gate")
	if _, err := os.Lstat(slot); !os.IsNotExist(err) {
		return StructuralGateReference{}, errors.New("gate slot unavailable; existing attempts require reconciliation")
	}
	a, err := ReadCandidate(ctx, c.Workspace.GitRepository, c.Candidate)
	if err != nil {
		return StructuralGateReference{}, &GateNotStartedError{err}
	}
	approval, err := s.authorizeStructuralGate(ctx, c, a, authority)
	if err != nil {
		return StructuralGateReference{}, &GateNotStartedError{err}
	}
	if err = os.Mkdir(slot, 0700); err != nil {
		return StructuralGateReference{}, errors.New("gate slot unavailable; existing attempts require reconciliation")
	}
	artifact := StructuralGateArtifact{Candidate: c.Candidate, Head: a.Head, Commit: a.Commit, Tree: a.Tree, Command: c, Approval: approval, Outcome: StructuralGateOperationalFailure}
	if err = writeCandidateRecord(filepath.Join(slot, "intent.json"), artifact); err != nil {
		return StructuralGateReference{}, err
	}
	err = s.runStructuralGate(ctx, c, a, authority, slot, &artifact)
	if err != nil {
		artifact.Error = err.Error()
		artifact.Outcome = StructuralGateOperationalFailure
	}
	artifact.Cancelled = errors.Is(ctx.Err(), context.Canceled) || errors.Is(err, context.Canceled)
	return retainExecutedStructuralGate(slot, artifact)
}

func retainExecutedStructuralGate(slot string, artifact StructuralGateArtifact) (StructuralGateReference, error) {
	ref, err := retainStructuralGate(slot, artifact)
	return ref, errors.Join(err, processCleanupError(artifact.Build), processCleanupError(artifact.Check))
}

func (s *Store) runStructuralGate(ctx context.Context, c StructuralGateCommand, a CandidateArtifact, authority StructuralGateAuthority, slot string, out *StructuralGateArtifact) error {
	binary := filepath.Join(slot, "structurecheck")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	env, err := structuralBuildEnvironment(slot, c.GoExecutable)
	if err != nil {
		return err
	}
	if _, err = s.authorizeStructuralGate(ctx, c, a, authority); err != nil {
		return err
	}
	out.Build = gateProcess(ctx, c, c.GoExecutable, []string{"build", "-mod=readonly", "-o", binary, "./cmd/structurecheck"}, env)
	if err = structuralProcessComplete(out.Build); err != nil {
		return err
	}
	if out.Build.ExitCode != 0 {
		return errors.New("fresh checker build failed; no binary fallback")
	}
	if _, err = s.authorizeStructuralGate(ctx, c, a, authority); err != nil {
		return err
	}
	out.BinaryDigest, err = processExecutable(binary)
	if err != nil {
		return err
	}
	out.Check = gateProcess(ctx, c, binary, []string{"-root", "."}, []string{})
	if err = structuralProcessComplete(out.Check); err != nil {
		return err
	}
	if _, err = s.authorizeStructuralGate(ctx, c, a, authority); err != nil {
		return err
	}
	digest, err := processExecutable(binary)
	if err != nil || digest != out.BinaryDigest {
		return errors.New("checker binary changed during validation")
	}
	return classifyStructuralGate(out)
}

func gateProcess(ctx context.Context, c StructuralGateCommand, executable string, args, env []string) processReceipt {
	r := processReceipt{Workspace: c.Workspace.Path, Scratch: c.Execution.Scratch, Executable: executable, Environment: env, Status: ToolEffectUnknown, OutputLimit: 32 * 1024 * 1024}
	var err error
	r.ExecutableDigest, err = processExecutable(executable)
	if err != nil {
		r.Error = err.Error()
		return r
	}
	executeProcess(ctx, processRequest{Executable: executable, Args: args}, &r)
	if structuralProcessComplete(r) == nil {
		r.Error = ""
		r.Status = ToolSucceeded
		if r.ExitCode != 0 {
			r.Status = ToolFailed
		}
	}
	return r
}

func structuralProcessComplete(r processReceipt) error {
	if !r.Activated || !r.Exited || !r.DescendantsCleared || !r.DrainComplete || r.Truncated {
		return errors.New("gate process execution, cleanup or output incomplete")
	}
	if r.StopReason != "" || r.SignalError != "" || r.DescendantError != "" || r.ExitCode < 0 || (r.ExitCode == 0 && r.WaitError != "") {
		return errors.New("gate process stopped or effect unsettled")
	}
	return nil
}
