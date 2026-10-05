package gitops

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGitVersionRequiresNULWorktreeSupport(t *testing.T) {
	for _, tc := range []struct {
		version string
		accept  bool
	}{
		{"git version 1.99.0", false},
		{"git version 2.35.9", false},
		{"git version 2.36.0", true},
		{"git version 2.36.0.windows.1", true},
		{"git version 3.0.0", true},
		{"git version unknown", false},
		{"git version 2.invalid.0", false},
	} {
		if err := checkVersion(tc.version); (err == nil) != tc.accept {
			t.Errorf("%q: %v (accept=%v)", tc.version, err, tc.accept)
		}
	}
}

func TestGitErrorsOmitPrivatePaths(t *testing.T) {
	r, dir, _ := repository(t)
	private := filepath.Join(dir, "private-missing-directory")
	_, err := r.run(context.Background(), private, nil, nil, "rev-parse", "HEAD")
	var status *exec.ExitError
	if !errors.As(err, &status) || status.ExitCode() != 128 {
		t.Fatalf("process status lost: %v", err)
	}
	if !strings.Contains(err.Error(), "git rev-parse") {
		t.Fatalf("operation lost: %v", err)
	}
	for _, secret := range []string{private, filepath.ToSlash(private), "private-missing-directory"} {
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("private path in error: %v", err)
		}
	}
}
