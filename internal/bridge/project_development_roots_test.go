package bridge

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestProjectDevelopmentStartsWithMissingRoots(t *testing.T) {
	_, candidate, _ := preparationFixture(t)
	repository, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	goPath, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	data := t.TempDir()
	worktrees := filepath.Join(data, "worktrees")
	scratch := filepath.Join(data, "scratch")
	runtimeConfig := resolvedTestConfig(t, data)
	runtimeConfig.ExecutionCapacity = 1
	api := LocalAPIConfig{
		Project: "fresh-root-project", Principal: "operator", AuthorityRevision: "fresh-roots", Mutations: true, Administrator: true,
		CrewCeiling: flow.ExecutionLimits{Concurrency: 1}, ProjectCeiling: flow.ExecutionLimits{Concurrency: 1},
		Development: &ProjectDevelopmentConfig{GitRepository: repository, RoleContractRepository: repository, WorktreeRoot: worktrees, ScratchRoot: scratch, IntegrationGitTarget: candidate.IntegrationGitTarget, GoExecutable: goPath},
	}
	for attempt := 0; attempt < 2; attempt++ {
		server, _, startErr := StartLocalAPI(t.Context(), runtimeConfig, api)
		if startErr != nil {
			t.Fatalf("attempt %d: %v", attempt+1, startErr)
		}
		if closeErr := server.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
	}
	for _, path := range []string{worktrees, scratch} {
		if info, err := os.Stat(path); err != nil || !info.IsDir() {
			t.Fatalf("project execution root was not created: path=%s info=%v error=%v", path, info, err)
		}
	}
}

func TestProjectDevelopmentRejectsUnsafePathsBeforeCreatingRoots(t *testing.T) {
	_, candidate, _ := preparationFixture(t)
	parent := t.TempDir()
	config := ProjectDevelopmentConfig{
		GitRepository:        filepath.Join(parent, "missing-source"),
		WorktreeRoot:         filepath.Join(parent, "worktrees"),
		ScratchRoot:          filepath.Join(parent, "scratch"),
		IntegrationGitTarget: candidate.IntegrationGitTarget,
		GoExecutable:         filepath.Join(parent, "go"),
	}
	if err := validateProjectDevelopment(&config); err == nil {
		t.Fatal("missing source checkout was accepted")
	}
	assertProjectRootsAbsent(t, config)

	config.GitRepository = t.TempDir()
	if err := validateProjectDevelopment(&config); err == nil {
		t.Fatal("non-Git source directory was accepted")
	}
	assertProjectRootsAbsent(t, config)

	config.GitRepository = candidate.Workspace.GitRepository
	configuredTarget := config.IntegrationGitTarget
	config.IntegrationGitTarget.GitRepository = filepath.Join(parent, "missing-target")
	if err := validateProjectDevelopment(&config); err == nil {
		t.Fatal("missing integration target was accepted")
	}
	assertProjectRootsAbsent(t, config)

	config.IntegrationGitTarget = configuredTarget
	config.IntegrationGitTarget.Identity = "changed"
	if err := validateProjectDevelopment(&config); err == nil {
		t.Fatal("changed integration target pin was accepted")
	}
	assertProjectRootsAbsent(t, config)

	config.IntegrationGitTarget = configuredTarget
	outside := t.TempDir()
	link := filepath.Join(parent, "linked")
	linkDirectory(t, outside, link)
	config.ScratchRoot = filepath.Join(link, "scratch")
	if err := validateProjectDevelopment(&config); err == nil {
		t.Fatal("symlink or junction scratch root was accepted")
	}
	assertProjectRootsAbsent(t, config)
	if _, err := os.Stat(filepath.Join(outside, "scratch")); !os.IsNotExist(err) {
		t.Fatalf("unsafe root was created through symlink or junction: %v", err)
	}
}

func assertProjectRootsAbsent(t *testing.T, config ProjectDevelopmentConfig) {
	t.Helper()
	for _, path := range []string{config.WorktreeRoot, config.ScratchRoot} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("project root changed before source validation: path=%s error=%v", path, err)
		}
	}
}

func linkDirectory(t *testing.T, target, link string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		if output, err := exec.Command("cmd.exe", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
			t.Fatalf("directory junction: %v: %s", err, output)
		}
		return
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skip("directory symlink unavailable")
	}
}
