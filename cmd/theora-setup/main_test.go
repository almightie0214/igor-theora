package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/bridge"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestPrepareCreatesPinnedConfiguration(t *testing.T) {
	theoraRoot := repositoryRoot(t)
	projectRoot := testRepository(t)
	configPath, err := prepare(t.Context(), setupOptions{TheoraRoot: theoraRoot, ProjectRoot: projectRoot, Project: "sample"})
	if err != nil {
		t.Fatal(err)
	}
	config, err := bridge.ReadLocalAPIConfig(configPath)
	if err != nil {
		t.Fatal(err)
	}
	development := config.Development
	assertHostConfig(t, config)
	raw, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, removed := range [][]byte{[]byte("Concurrency"), []byte("Capacity"), []byte("Mutations"), []byte("Administrator")} {
		if bytes.Contains(raw, removed) {
			t.Fatalf("generated configuration contains removed field %q: %s", removed, raw)
		}
	}
	assertDevelopmentConfig(t, development, theoraRoot, projectRoot)
	branch := strings.TrimSpace(runGit(t, projectRoot, "symbolic-ref", "HEAD"))
	sourceHead := strings.TrimSpace(runGit(t, projectRoot, "rev-parse", "HEAD"))
	if targetHead := strings.TrimSpace(runGit(t, development.IntegrationGitTarget.GitRepository, "rev-parse", branch)); targetHead != sourceHead {
		t.Fatalf("target head %s != source head %s", targetHead, sourceHead)
	}
	pinned, err := studio.PinIntegrationGitTarget(context.Background(), "sample:"+branch, development.IntegrationGitTarget.GitRepository, branch)
	if err != nil || pinned != development.IntegrationGitTarget {
		t.Fatalf("unexpected target pin: %+v error=%v", development.IntegrationGitTarget, err)
	}
}

func assertHostConfig(t *testing.T, config bridge.LocalAPIConfig) {
	t.Helper()
	if config.Project != "sample" || config.Principal != "local-operator" || config.AuthorityRevision != "fresh-clone-bootstrap" {
		t.Fatalf("unexpected host identity: %+v", config)
	}
	if len(config.TemporaryTools) != 0 {
		t.Fatalf("unexpected host limits: %+v", config)
	}
}

func assertDevelopmentConfig(t *testing.T, development *bridge.ProjectDevelopmentConfig, theoraRoot, projectRoot string) {
	t.Helper()
	if development == nil {
		t.Fatal("missing development config")
	}
	if development.GitRepository != projectRoot || development.RoleContractRepository != theoraRoot || development.IntegrationGitTarget.GitRepository != projectRoot {
		t.Fatalf("unexpected development repositories: %+v", development)
	}
	if development.WorktreeRoot != filepath.Join(theoraRoot, ".theora", "worktrees") || development.ScratchRoot != filepath.Join(theoraRoot, ".theora", "scratch") {
		t.Fatalf("unexpected development roots: %+v", development)
	}
}

func TestPrepareRefusesExistingState(t *testing.T) {
	theoraRoot := repositoryRoot(t)
	projectRoot := testRepository(t)
	o := setupOptions{TheoraRoot: theoraRoot, ProjectRoot: projectRoot, Project: "sample"}
	configPath, err := prepare(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = prepare(t.Context(), o); err == nil || !strings.Contains(err.Error(), "configuration already exists") {
		t.Fatal("existing configuration was not rejected", err)
	}
	o.ProjectRoot = filepath.Join(t.TempDir(), "missing")
	if _, err = prepare(t.Context(), o); err == nil || !strings.Contains(err.Error(), configPath) {
		t.Fatal("existing configuration did not take precedence", err)
	}
	after, _ := os.ReadFile(configPath)
	if string(after) != string(original) {
		t.Fatal("existing configuration changed")
	}
}

func TestPrepareRejectsTargetResidueAndDetachedHead(t *testing.T) {
	t.Run("target residue", func(t *testing.T) {
		theoraRoot := repositoryRoot(t)
		if err := os.MkdirAll(filepath.Join(theoraRoot, ".theora", "data", "integration.git"), 0700); err != nil {
			t.Fatal(err)
		}
		_, err := prepare(t.Context(), setupOptions{TheoraRoot: theoraRoot, ProjectRoot: testRepository(t), Project: "sample"})
		if err == nil || !strings.Contains(err.Error(), "integration target exists without configuration") {
			t.Fatal("target residue was not rejected", err)
		}
	})
	t.Run("detached", func(t *testing.T) {
		theoraRoot := repositoryRoot(t)
		projectRoot := testRepository(t)
		runGit(t, projectRoot, "checkout", "--detach")
		if _, err := prepare(t.Context(), setupOptions{TheoraRoot: theoraRoot, ProjectRoot: projectRoot, Project: "sample"}); err == nil || !strings.Contains(err.Error(), "direct, born branch") {
			t.Fatal("detached HEAD was not rejected", err)
		}
	})
	t.Run("unborn", func(t *testing.T) {
		theoraRoot := repositoryRoot(t)
		projectRoot := t.TempDir()
		runGit(t, projectRoot, "init", "-b", "main")
		if _, err := prepare(t.Context(), setupOptions{TheoraRoot: theoraRoot, ProjectRoot: projectRoot, Project: "sample"}); err == nil || !strings.Contains(err.Error(), "contain a commit") {
			t.Fatal("unborn HEAD was not rejected", err)
		}
	})
}

func TestPrepareRequiresProjectForAnotherCheckout(t *testing.T) {
	if _, err := prepare(t.Context(), setupOptions{TheoraRoot: repositoryRoot(t), ProjectRoot: testRepository(t)}); err == nil || !strings.Contains(err.Error(), "Project identity") {
		t.Fatal("external checkout without Project was accepted", err)
	}
}

func repositoryRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	runGit(t, "", "clone", "--no-local", filepath.Join("..", ".."), root)
	return root
}

func testRepository(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	runGit(t, root, "init", "-b", "main")
	runGit(t, root, "config", "user.email", "fixture@example.com")
	runGit(t, root, "config", "user.name", "Fixture")
	if err := os.WriteFile(filepath.Join(root, "source.txt"), []byte("source\n"), 0600); err != nil {
		t.Fatal(err)
	}
	runGit(t, root, "add", "source.txt")
	runGit(t, root, "commit", "-m", "initial")
	return root
}

func runGit(t *testing.T, directory string, arguments ...string) string {
	t.Helper()
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	args := arguments
	if directory != "" {
		args = append([]string{"-C", directory}, arguments...)
	}
	output, err := exec.Command(gitPath, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, output)
	}
	return string(output)
}
