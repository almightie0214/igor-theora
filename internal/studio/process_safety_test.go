package studio

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestProcessDispatchFences(t *testing.T) {
	s, c := processFixture(t)
	check := func(context.Context, ProcessApproval) error { return nil }
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.spawnProcess(canceled, c, check); err == nil {
		t.Fatal("canceled spawn accepted")
	}
	if _, err := s.spawnProcess(context.Background(), c, func(context.Context, ProcessApproval) error { return errors.New("policy revoked") }); err == nil {
		t.Fatal("current policy ignored")
	}
	bad := c
	bad.Executable = filepath.Join("relative", "program")
	if _, err := s.spawnProcess(context.Background(), bad, check); err == nil {
		t.Fatal("relative executable accepted")
	}
	bad = c
	bad.Args = []string{"nul\x00arg"}
	if _, err := s.spawnProcess(context.Background(), bad, check); err == nil {
		t.Fatal("NUL argument accepted")
	}
	bad = c
	bad.Lane.Agent = "other"
	if _, err := s.spawnProcess(context.Background(), bad, check); err == nil {
		t.Fatal("foreign principal accepted")
	}
	r, err := s.spawnProcess(context.Background(), c, check)
	if err != nil {
		t.Fatal(err)
	}
	c.Args = append(c.Args, "different")
	if _, err = s.spawnProcess(context.Background(), c, check); !errors.Is(err, ErrConflict) {
		t.Fatalf("conflict: %v", err)
	}
	if r.ExecutableDigest == ([32]byte{}) {
		t.Fatal("missing executable identity")
	}
	if runtime.GOOS == "windows" {
		if len(r.Environment) != 1 || !strings.HasPrefix(r.Environment[0], "SystemRoot=") || !filepath.IsAbs(strings.TrimPrefix(r.Environment[0], "SystemRoot=")) {
			t.Fatalf("expected only the Windows system root: %v", r.Environment)
		}
	} else if len(r.Environment) != 0 {
		t.Fatalf("unexpected inherited environment: %v", r.Environment)
	}
}

func TestProcessProfileDeny(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "profiles.sqlite"))
	c := manifestFixture(t, s)
	m, err := admitSessionFixture(s, context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	call := processRequest{Lane: c.Lane, Run: m.ID, Call: "call", Invocation: "inv", Executable: filepath.Join(t.TempDir(), "missing")}
	if _, err = s.spawnProcess(context.Background(), call, func(context.Context, ProcessApproval) error { return nil }); err == nil {
		t.Fatal("unselected profile accepted")
	}
	a := ApprovalCommand{Profile: "sandbox", Platform: "windows/amd64"}
	if err = validateApproval(a); err == nil {
		t.Fatal("sandbox accepted")
	}
}
