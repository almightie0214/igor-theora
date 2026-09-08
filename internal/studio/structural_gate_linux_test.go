//go:build linux && amd64

package studio

import (
	"context"
	"testing"
)

func TestStructuralGateLinuxBuildRemainsFailClosed(t *testing.T) {
	s, c, authority := structuralGateFixture(t, gateFixtureSource)
	ref, err := s.ExecuteStructuralGate(context.Background(), c, authority)
	if err != nil {
		t.Fatal(err)
	}
	a, err := ReadStructuralGate(ref)
	if err != nil {
		t.Fatal(err)
	}
	assertStructuralGateLinuxBuildUnsettled(t, a.Build)
	if a.Outcome != StructuralGateOperationalFailure || a.Error == "" || a.Check.Activated || a.Check.Exited || a.BinaryDigest != ([32]byte{}) {
		t.Fatalf("unsettled build admitted checker: %+v", a)
	}
	if a.Candidate != c.Candidate || a.Tree == "" {
		t.Fatal("lost failure candidate binding", a)
	}
	if _, err := s.ExecuteStructuralGate(context.Background(), c, authority); err == nil {
		t.Fatal("unknown-effect gate slot replayed")
	}
}

func assertStructuralGateLinuxBuildUnsettled(t *testing.T, build processReceipt) {
	t.Helper()
	// Successful child exit is not evidence that descendants cannot escape the
	// process group. Preserve unknown effect even for a successful fresh build.
	if !build.Activated || !build.Exited || build.ExitCode != 0 || !build.DrainComplete {
		t.Fatalf("expected completed build: %+v", build)
	}
	if build.DescendantsCleared || build.DescendantError != "Linux group escape cannot be excluded" || build.Status != ToolEffectUnknown {
		t.Fatalf("lost Linux descendant uncertainty: %+v", build)
	}
}
