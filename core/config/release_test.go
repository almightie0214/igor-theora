package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigReleaseBranchMustDifferFromBranch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "theora.json")
	for _, data := range []string{
		`{"project":{"release_branch":"main"}}`,
		`{"project":{"branch":"core/p2","release_branch":"core/p2"}}`,
	} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil || !strings.Contains(err.Error(), "project.release_branch must differ from project.branch") {
			t.Fatalf("Load(%s) = %v", data, err)
		}
	}
	cfg := Default(t.TempDir(), t.TempDir())
	cfg.Project.ReleaseBranch = cfg.Project.Branch
	if err := Save(path, cfg); err == nil {
		t.Fatal("Save accepted identical branches")
	}
}

func TestConfigRejectsReleaseHeadBranch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "theora.json")
	for _, tc := range []struct {
		branch, release string
		bad             bool
	}{
		{"theora-release", "main", true},
		{"core/p2", "theora-release", true},
		{"theora-release", "theora-release", true},
		{"theora-release", "", false},
		{"core/p2", "main", false},
	} {
		cfg := Default(t.TempDir(), t.TempDir())
		cfg.Project.Branch, cfg.Project.ReleaseBranch = tc.branch, tc.release
		err := Save(path, cfg)
		if tc.bad {
			if err == nil || !strings.Contains(err.Error(), "theora-release는 release PR head 전용 브랜치다") {
				t.Fatalf("Save(%+v): %v", tc, err)
			}
		} else if err != nil {
			t.Fatal(err)
		}
		data := `{"project":{"branch":"` + tc.branch + `","release_branch":"` + tc.release + `"}}`
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		_, err = Load(path)
		if tc.bad {
			if err == nil || !strings.Contains(err.Error(), "theora-release는 release PR head 전용 브랜치다") {
				t.Fatalf("Load(%+v): %v", tc, err)
			}
		} else if err != nil {
			t.Fatal(err)
		}
	}
}

func TestConfigReleaseBranchOptionalString(t *testing.T) {
	path := filepath.Join(t.TempDir(), "theora.json")
	for _, data := range []string{`{}`, `{"project":{"release_branch":""}}`, `{"project":{"branch":"core/p2","release_branch":"main"}}`} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err != nil {
			t.Fatalf("Load(%s) = %v", data, err)
		}
	}
	for _, value := range []string{`null`, `1`, `true`, `[]`, `{}`} {
		data := `{"project":{"release_branch":` + value + `}}`
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil {
			t.Fatalf("Load(%s) succeeded", data)
		}
	}
}
