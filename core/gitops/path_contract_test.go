package gitops

import (
	"os"
	"path/filepath"
	"strings"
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
	t.Run("installed_paths", gitInstalledPaths)
	t.Run("gh_installed_paths", ghInstalledPaths)
	t.Run("not_found", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		got, err := executablePath("git", func() []string { return []string{t.TempDir()} })
		if err == nil || got != "" {
			t.Fatalf("missing git = %q, %v; want error", got, err)
		}
		for _, text := range []string{"winget install --id Git.Git -e --source winget", "https://git-scm.com/download/win"} {
			if !strings.Contains(err.Error(), text) {
				t.Fatalf("missing installation guide %q: %v", text, err)
			}
		}
	})
}

func ghInstalledPaths(t *testing.T) {
	dir, old := t.TempDir(), t.TempDir()
	t.Setenv("PATH", old)
	t.Setenv("PATHEXT", ".EXE")
	for _, name := range []string{"gh", "gh.exe"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0700); err != nil {
			t.Fatal(err)
		}
	}
	got, err := executablePath("gh", func() []string { return []string{old, dir, dir + string(filepath.Separator)} })
	if err != nil || (got != filepath.Join(dir, "gh") && got != filepath.Join(dir, "gh.exe")) {
		t.Fatalf("installed gh = %q, %v", got, err)
	}
	if got := os.Getenv("PATH"); got != old+string(os.PathListSeparator)+dir {
		t.Fatalf("PATH changed order or duplicated entries: %q", got)
	}
	if again, err := Executable("gh"); err != nil || again != got {
		t.Fatalf("public gh lookup = %q, %v; want %q", again, err, got)
	}
	t.Setenv("PATH", old)
	if _, err := executablePath("gh", func() []string { return nil }); err == nil || !strings.Contains(err.Error(), "winget install --id GitHub.cli -e --source winget") || !strings.Contains(err.Error(), "gh auth login") {
		t.Fatalf("missing gh guide: %v", err)
	}
	if err := os.WriteFile(filepath.Join(old, "gh"), nil, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, "gh.exe"), nil, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := executablePath("gh", func() []string { t.Fatal("existing executable refreshed PATH"); return nil }); err != nil {
		t.Fatal(err)
	}
}

func gitInstalledPaths(t *testing.T) {
	for _, tc := range []struct {
		name          string
		user, wrapper bool
	}{
		{"system_path", false, false},
		{"user_path_wrapper", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "cmd")
			direct := filepath.Join(root, "mingw64", "bin", "git.exe")
			if err := os.MkdirAll(filepath.Dir(direct), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"git", "git.exe"} {
				if err := os.WriteFile(filepath.Join(dir, name), nil, 0700); err != nil {
					t.Fatal(err)
				}
			}
			want := filepath.Join(dir, "git.exe")
			if tc.wrapper {
				if err := os.WriteFile(direct, nil, 0700); err != nil {
					t.Fatal(err)
				}
				want = direct
			}
			oldPath := filepath.Join(root, "missing")
			t.Setenv("PATH", oldPath)
			t.Setenv("PATHEXT", ".EXE")
			paths := []string{oldPath + string(os.PathListSeparator) + dir}
			if tc.user {
				paths = []string{oldPath, dir}
			}
			got, err := executablePath("git", func() []string { return paths })
			if err != nil || (got != want && got != filepath.Join(dir, "git")) {
				t.Fatalf("installed git = %q, %v; want %q", got, err, want)
			}
			if got := os.Getenv("PATH"); got != oldPath+string(os.PathListSeparator)+dir {
				t.Fatalf("child PATH = %q; want installed directory after %q", got, oldPath)
			}
			if got, err := Executable(); err != nil || got == "" {
				t.Fatalf("next lookup = %q, %v; want propagated git", got, err)
			}
		})
	}
}
