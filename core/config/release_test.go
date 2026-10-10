package config

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigRejectsReleaseBranch(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".theora", "config", "theora.json")
	for _, value := range []string{`"main"`, `""`, `null`, `1`, `true`, `[]`, `{}`} {
		_, err := Parse(path, []byte(`{"project":{"release_branch":`+value+`}}`))
		if err == nil || !strings.Contains(err.Error(), "release_branch는 Goal 착륙(p2-goal-branch)으로 대체됐다: project.branch를 main으로 바꾸고 release_branch를 지운다") {
			t.Fatalf("value %s error %v", value, err)
		}
	}
}
func TestConfigReleaseBranchMustDifferFromBranch(t *testing.T) {
	cfg := Default(t.TempDir(), t.TempDir())
	cfg.Project.ReleaseBranch = "main"
	if err := Save(filepath.Join(t.TempDir(), "theora.json"), cfg); err == nil {
		t.Fatal("Save accepted removed release setting")
	}
}
func TestConfigRejectsReleaseHeadBranch(t *testing.T) {
	cfg, err := Parse(filepath.Join(t.TempDir(), ".theora", "config", "theora.json"), []byte(`{"project":{"branch":"theora-release"}}`))
	if err != nil || cfg.Project.Branch != "theora-release" {
		t.Fatalf("ordinary branch name: %+v %v", cfg, err)
	}
}
func TestConfigReleaseBranchOptionalString(t *testing.T) {
	for _, data := range []string{`{}`, `{"project":{"branch":"main"}}`} {
		cfg, err := Parse(filepath.Join(t.TempDir(), ".theora", "config", "theora.json"), []byte(data))
		if err != nil || cfg.Project.ReleaseBranch != "" {
			t.Fatalf("config %+v %v", cfg, err)
		}
	}
}
