package studio

import (
	"context"
	"fmt"
	"github.com/almightie0214/igor-theora/internal/structurecheck"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func copyGateChecker(t *testing.T, repo string) {
	t.Helper()
	candidateWrite(t, repo, "go.mod", "module github.com/almightie0214/igor-theora\n\ngo 1.26\n")
	var fixture strings.Builder
	fixture.WriteString("package fixture\n")
	for i := range 200 {
		fmt.Fprintf(&fixture, "func F%d() {}\n", i)
	}
	candidateWrite(t, repo, "report_size.go", fixture.String())
	for _, dir := range []string{"cmd/structurecheck", "internal/structurecheck"} {
		if err := os.MkdirAll(filepath.Join(repo, dir), 0700); err != nil {
			t.Fatal(err)
		}
		entries, err := os.ReadDir(filepath.Join("..", "..", dir))
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
				continue
			}
			data, err := os.ReadFile(filepath.Join("..", "..", dir, entry.Name()))
			if err != nil {
				t.Fatal(err)
			}
			candidateWrite(t, repo, filepath.Join(dir, entry.Name()), string(data))
		}
	}
}

func TestStructuralGateNativeRepositoryChecker(t *testing.T) {
	requireStructuralGateCheckerExecution(t)
	s, c, authority := structuralGateFixture(t, "")
	t.Setenv("GOTOOLCHAIN", "invalid-ambient-canary")
	t.Setenv("GOFLAGS", "-invalid-ambient-canary")
	ref, err := s.ExecuteStructuralGate(context.Background(), c, authority)
	if err != nil {
		t.Fatal(err)
	}
	a, err := ReadStructuralGate(ref)
	if err != nil || a.Outcome != StructuralGatePass || a.PolicyDigest != structurecheck.CurrentPolicyDigest() {
		t.Fatalf("real checker: %+v %v", a, err)
	}
	if len(a.Check.Stdout) <= MaxToolOutputBytes {
		t.Fatal("fixture no longer covers reports above Tool output cap")
	}
}

func TestStructuralGateRejectsPresentEmptyPolicyIdentity(t *testing.T) {
	requireStructuralGateCheckerExecution(t)
	for _, digest := range []string{`""`, `null`} {
		t.Run(digest, func(t *testing.T) {
			s, c, authority := structuralGateFixture(t, "", map[string]string{
				"structure-exceptions.json": `{"policy_digest":` + digest + `,"entries":[]}`,
			})
			ref, err := s.ExecuteStructuralGate(context.Background(), c, authority)
			if err != nil {
				t.Fatal(err)
			}
			a, err := ReadStructuralGate(ref)
			if err != nil || a.Outcome != StructuralGateOperationalFailure || a.Check.ExitCode != 2 {
				t.Fatalf("invalid manifest gate outcome=%s exit=%d error=%v", a.Outcome, a.Check.ExitCode, err)
			}
		})
	}
}

func TestStructuralGateCancelJoinsProcess(t *testing.T) {
	requireStructuralGateCheckerExecution(t)
	source := strings.Replace(gateFixtureSource, `"fmt"; "os"`, `"fmt"; "os"; "time"`, 1)
	source = strings.Replace(source, "func main() {", "func main() { time.Sleep(time.Minute)", 1)
	s, c, authority := structuralGateFixture(t, source)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	authority.Current = func(context.Context, ProcessApproval) error {
		calls++
		if calls == 3 {
			cancel()
		}
		return nil
	}
	ref, err := s.ExecuteStructuralGate(ctx, c, authority)
	if err != nil {
		t.Fatal(err)
	}
	a, err := ReadStructuralGate(ref)
	if err != nil || a.Outcome != StructuralGateOperationalFailure || a.Check.Activated {
		t.Fatalf("cancel ignored: %+v %v", a, err)
	}
}
