package gitops

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGitPathSkipsWrapper(t *testing.T) {
	for _, tc := range []struct {
		name, dir, target string
		direct, directory bool
	}{
		{"wrapper", "cmd", "mingw64/bin/git.exe", true, false},
		{"missing_binary", "cmd", "cmd/git.exe", false, false},
		{"directory_not_binary", "cmd", "cmd/git.exe", false, true},
		{"other_install", "bin", "bin/git.exe", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, tc.dir)
			direct := filepath.Join(root, "mingw64", "bin", "git.exe")
			if err := os.MkdirAll(filepath.Dir(direct), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			// Both names let LookPath use its native executable naming rules.
			for _, name := range []string{"git", "git.exe"} {
				if err := os.WriteFile(filepath.Join(dir, name), nil, 0700); err != nil {
					t.Fatal(err)
				}
			}
			if tc.direct {
				if err := os.WriteFile(direct, nil, 0700); err != nil {
					t.Fatal(err)
				}
			}
			if tc.directory {
				if err := os.Mkdir(direct, 0700); err != nil {
					t.Fatal(err)
				}
			}
			want := filepath.Join(root, filepath.FromSlash(tc.target))
			// Check the Windows installation shape on every OS, without exec.
			if got := directGitPath(filepath.Join(dir, "git.exe")); got != want {
				t.Fatalf("direct path = %q; want %q", got, want)
			}
			t.Setenv("PATH", dir)
			t.Setenv("PATHEXT", ".EXE")
			got, err := gitExecutable()
			if err != nil || (got != want && got != filepath.Join(dir, "git")) {
				t.Fatalf("PATH selection = %q, %v; want %q or extensionless git", got, err, want)
			}
		})
	}
	t.Run("not_found", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		if got, err := gitExecutable(); err == nil || got != "" {
			t.Fatalf("missing git = %q, %v; want error", got, err)
		}
	})
}
