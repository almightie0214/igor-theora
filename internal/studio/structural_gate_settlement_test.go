package studio

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGateEffectSettlementIsSeparateFromVerdict(t *testing.T) {
	for _, tc := range []struct {
		name    string
		p       processReceipt
		settled bool
	}{
		{"not started", processReceipt{}, true},
		{"suspended child", processReceipt{PID: 12}, false},
		{"running", processReceipt{PID: 12, Activated: true}, false},
		{"joined cancellation", processReceipt{PID: 12, Activated: true, Exited: true, DescendantsCleared: true, DrainComplete: true, StopReason: "canceled", ExitCode: 1}, true},
		{"truncated report", processReceipt{PID: 12, Activated: true, Exited: true, DescendantsCleared: true, DrainComplete: true, Truncated: true}, true},
		{"unknown descendants", processReceipt{PID: 12, Activated: true, Exited: true, DrainComplete: true}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := StructuralGateEffectsSettled(StructuralGateArtifact{Build: tc.p, Outcome: StructuralGateOperationalFailure}); got != tc.settled {
				t.Fatalf("settled=%v", got)
			}
		})
	}
}

func TestGateLiteralBlobMatchesGit(t *testing.T) {
	for _, format := range []string{"sha1", "sha256"} {
		t.Run(format, func(t *testing.T) {
			repo := candidateTempDir(t)
			worktreeGit(t, repo, "init", "--object-format="+format)
			path := filepath.Join(repo, "literal file.txt")
			if err := os.WriteFile(path, []byte("line one\r\nline two\x00\n"), 0600); err != nil {
				t.Fatal(err)
			}
			expected := strings.TrimSpace(worktreeGit(t, repo, "hash-object", "--no-filters", "--", path))
			info, _ := os.Stat(path)
			got, err := literalGateBlob(path, info.Size(), len(expected))
			if err != nil || got != expected {
				t.Fatal(got, expected, err)
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := validateGateTreeBytes(ctx, t.TempDir(), "irrelevant"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestGateCancellationRetainsStoppedEvidence(t *testing.T) {
	s, c, authority := structuralGateFixture(t, gateFixtureSource)
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	authority.Current = func(context.Context, ProcessApproval) error {
		calls++
		if calls == 2 {
			cancel()
			return ctx.Err()
		}
		return nil
	}
	ref, err := s.ExecuteStructuralGate(ctx, c, authority)
	if err != nil {
		t.Fatal(err)
	}
	a, err := ReadSettledStructuralGate(ref)
	if err != nil || a.Outcome != StructuralGateOperationalFailure || a.Error != context.Canceled.Error() {
		t.Fatal(a.Error, err)
	}
	confirmed, err := ConfirmStructuralGateStopped(context.Background(), c.Execution.Scratch, c.Workspace.GitRepository, c.Candidate)
	if err != nil || confirmed != ref {
		t.Fatal(confirmed, err)
	}
	if _, err = s.ExecuteStructuralGate(ctx, c, authority); err == nil {
		t.Fatal("old slot replayed")
	} else {
		var noStart *GateNotStartedError
		if errors.As(err, &noStart) {
			t.Fatal("crashed/existing slot classified as fresh no-effect admission")
		}
	}
	if err = os.Remove(ref.Path); err != nil {
		t.Fatal(err)
	}
	if _, err = ConfirmStructuralGateStopped(context.Background(), c.Execution.Scratch, c.Workspace.GitRepository, c.Candidate); err == nil {
		t.Fatal("intent alone confirmed")
	}
}
