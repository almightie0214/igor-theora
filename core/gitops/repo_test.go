package gitops

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestInspectProjectWithoutCommit(t *testing.T) {
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir, err := os.MkdirTemp(cache, "theora-project-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	ctx := context.Background()
	r, failures := InspectProject(ctx, dir, "main")
	if r == nil || len(failures) != 0 {
		t.Fatal(r, failures)
	}
	if _, err := r.LocalIndex(ctx, "", "init", "-b", "main"); err != nil {
		t.Fatal(err)
	}
	if _, failures := InspectProject(ctx, dir, "main"); len(failures) != 0 {
		t.Fatal(failures)
	}
	if _, err := Open(ctx, dir, "main"); err == nil {
		t.Fatal("Open accepted a branch without a commit")
	}
	if _, err := os.Stat(filepath.Join(dir, ".theora")); !os.IsNotExist(err) {
		t.Fatal("inspection wrote project state", err)
	}
}

func TestInspectProjectRejectsInvalidRoots(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	bare := t.TempDir()
	gitTest(t, bare, "init", "--bare")
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("not a directory"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{bare, file, filepath.Join(t.TempDir(), "missing")} {
		if _, failures := InspectProject(context.Background(), path, "main"); len(failures) == 0 {
			t.Fatal("accepted invalid root", path)
		}
	}
	if _, failures := InspectProject(context.Background(), t.TempDir(), "bad branch"); len(failures) == 0 {
		t.Fatal("accepted invalid branch")
	}
}

func TestGitVersionRequiresNULWorktreeSupport(t *testing.T) {
	t.Parallel()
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

func TestExecuteReportsContextError(t *testing.T) {
	t.Parallel()
	r, dir, _ := repository(t)
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	expired, cancelDeadline := context.WithDeadline(context.Background(), time.Unix(1, 0))
	defer cancelDeadline()

	for _, tc := range []struct {
		name string
		ctx  context.Context
		want error
	}{
		{"canceled", canceled, context.Canceled},
		{"deadline", expired, context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := r.execute(tc.ctx, dir, nil, nil, outputLimit, "rev-parse", "HEAD")
			if !errors.Is(err, tc.want) {
				t.Fatalf("expected %v, got %v", tc.want, err)
			}
			if !strings.HasPrefix(err.Error(), "git rev-parse: ") {
				t.Fatalf("git operation prefix lost: %v", err)
			}
		})
	}
}

func TestGitErrorsOmitPrivatePaths(t *testing.T) {
	t.Parallel()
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
