package studio

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func structuralGateFixture(t *testing.T, source string, files ...map[string]string) (*Store, StructuralGateCommand, StructuralGateAuthority) {
	t.Helper()
	if runtime.GOARCH != "amd64" || (runtime.GOOS != "windows" && runtime.GOOS != "linux") {
		t.Skip("gate process approval supports only Windows/amd64 and Linux/amd64")
	}
	c, lease, _ := candidateFixture(t, "fast-forward")
	candidateWrite(t, c.Workspace.GitRepository, "go.mod", "module fixture\n\ngo 1.26\n")
	if err := os.MkdirAll(filepath.Join(c.Workspace.GitRepository, "cmd", "structurecheck"), 0700); err != nil {
		t.Fatal(err)
	}
	if source == "" {
		copyGateChecker(t, c.Workspace.GitRepository)
	} else {
		candidateWrite(t, c.Workspace.GitRepository, "cmd/structurecheck/main.go", source)
	}
	for _, extra := range files {
		for path, contents := range extra {
			candidateWrite(t, c.Workspace.GitRepository, path, contents)
		}
	}
	candidateCommit(t, c.Workspace.GitRepository)
	c.Workspace.BaseCommit = strings.TrimSpace(worktreeGit(t, c.Workspace.GitRepository, "rev-parse", "HEAD"))
	c.IntegrationGitTarget = candidateTargetFixture(t, c.Workspace.GitRepository, c.IntegrationBranchRef)
	ref, err := PrepareCandidate(context.Background(), c, lease)
	if err != nil {
		t.Fatal(err)
	}
	w, err := AllocateWorktree(context.Background(), c.Workspace, lease)
	if err != nil {
		t.Fatal(err)
	}
	goExe, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	_, s := openJournal(t, filepath.Join(candidateTempDir(t), "studio.db"))
	g := StructuralGateCommand{Candidate: ref, Workspace: w, GoExecutable: goExe, Execution: ExecutionScope{Workspace: w.Path, Scratch: candidateTempDir(t), Profile: "trusted-local-" + runtime.GOOS, Revision: 1, Platform: runtime.GOOS + "/" + runtime.GOARCH}}
	g.Execution.ScopeDigest = StructuralGateScopeDigest(g)
	a, err := approveProcessFixture(s, context.Background(), ApprovalCommand{Project: w.Origin.Project, Command: "gate-approval", Approver: "operator", PolicyRevision: "policy", Profile: g.Execution.Profile, ProfileRevision: 1, Platform: g.Execution.Platform, ScopeDigest: g.Execution.ScopeDigest, RiskRevision: ProcessRiskRevision, ApprovedAt: time.Now().Add(-time.Minute), ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	g.Execution.ApprovalID = a.ID
	return s, g, StructuralGateAuthority{Lease: lease, Current: func(context.Context, ProcessApproval) error { return nil }}
}

const gateFixtureSource = `package main
import ("fmt"; "os")
func main() {
 fmt.Fprintln(os.Stderr, "diagnostic")
 fmt.Println(` + "`" + `{"policy_digest":"1111111111111111111111111111111111111111111111111111111111111111","root":".","summary":{"complete":true,"blocking_findings":0,"soft_warnings":1},"findings":[{"severity":"soft"}],"errors":[]}` + "`" + `)
}
`

// Checker-stage tests require confirmed descendant cleanup, which only the
// Windows/amd64 executor currently provides. Linux has a separate fail-closed test.
func requireStructuralGateCheckerExecution(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "windows" || runtime.GOARCH != "amd64" {
		t.Skip("checker execution requires Windows/amd64 descendant cleanup evidence")
	}
}

func TestStructuralGateFreshBuildAndEvidence(t *testing.T) {
	requireStructuralGateCheckerExecution(t)
	s, c, authority := structuralGateFixture(t, gateFixtureSource)
	r, err := s.ExecuteStructuralGate(context.Background(), c, authority)
	if err != nil {
		t.Fatal(err)
	}
	a, err := ReadStructuralGate(r)
	if err != nil || a.Outcome != StructuralGatePass || !a.Check.Exited || a.Check.ExitCode != 0 || a.SoftWarnings != 1 {
		t.Fatalf("gate evidence: %+v %v", a, err)
	}
	if a.Candidate != c.Candidate || a.Tree == "" || string(a.Check.Stderr) != "diagnostic\n" || !strings.Contains(string(a.Check.Stdout), `"severity":"soft"`) {
		t.Fatal("lost candidate/report binding", a)
	}
	if a.Build.Executable != c.GoExecutable || a.Check.Executable == c.GoExecutable || a.BinaryDigest == ([32]byte{}) {
		t.Fatal("not a fresh direct-run", a)
	}
	if _, err = s.ExecuteStructuralGate(context.Background(), c, authority); err == nil {
		t.Fatal("replayed an existing execution slot")
	}
}

func TestStructuralGateBuildFailureNeverRunsOldBinary(t *testing.T) {
	s, c, authority := structuralGateFixture(t, "not Go source\n")
	candidateWrite(t, c.Execution.Scratch, "structurecheck.exe", "stale binary")
	r, err := s.ExecuteStructuralGate(context.Background(), c, authority)
	if err != nil {
		t.Fatal(err)
	}
	a, err := ReadStructuralGate(r)
	if err != nil || a.Outcome != StructuralGateOperationalFailure || a.Build.ExitCode == 0 || a.Check.Activated {
		t.Fatalf("build failure became gate result: %+v %v", a, err)
	}
}
