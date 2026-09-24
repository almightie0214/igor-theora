// theora-setup prepares the secret-free host configuration for local development.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/internal/bridge"
	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

const localCapacity = 3

type setupOptions struct {
	TheoraRoot, ProjectRoot, Project string
}

func main() {
	os.Exit(run(os.Args[1:], os.Stderr))
}

func run(arguments []string, stderr io.Writer) int {
	flags := flag.NewFlagSet("theora-setup", flag.ContinueOnError)
	flags.SetOutput(stderr)
	working, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	o := setupOptions{}
	flags.StringVar(&o.TheoraRoot, "theora-root", working, "physical Theora checkout")
	flags.StringVar(&o.ProjectRoot, "project-root", "", "physical project checkout; defaults to Theora")
	flags.StringVar(&o.Project, "project", "", "Project identity; required for another checkout")
	if err = flags.Parse(arguments); err != nil || flags.NArg() != 0 {
		if err == nil {
			fmt.Fprintln(stderr, "positional arguments are not supported")
		}
		return 2
	}
	config, err := prepare(context.Background(), o)
	if err != nil {
		fmt.Fprintln(stderr, "Theora setup failed:", err)
		return 1
	}
	fmt.Fprintln(stderr, "Theora configuration created:", config)
	return 0
}

func prepare(ctx context.Context, o setupOptions) (string, error) {
	gitPath, err := exec.LookPath("git")
	if err != nil {
		return "", errors.New("Git must be installed and available on PATH")
	}
	goPath, err := exec.LookPath("go")
	if err != nil {
		return "", errors.New("Go must be installed and available on PATH")
	}
	theoraRoot, err := physicalDirectory(o.TheoraRoot)
	if err != nil {
		return "", fmt.Errorf("Theora root: %w", err)
	}
	configPath, targetPath := setupStatePaths(theoraRoot)
	if err = requireAbsentSetupState(configPath, targetPath); err != nil {
		return "", err
	}
	projectRoot := o.ProjectRoot
	if projectRoot == "" {
		projectRoot = theoraRoot
	}
	projectRoot, err = physicalDirectory(projectRoot)
	if err != nil {
		return "", fmt.Errorf("project root: %w", err)
	}
	project := o.Project
	if projectRoot == theoraRoot && project == "" {
		project = "igor-theora"
	}
	if project == "" {
		return "", errors.New("Project identity is required for another checkout")
	}
	if len(project) > 256 || strings.TrimSpace(project) != project || strings.ContainsAny(project, "\x00\r\n") {
		return "", errors.New("invalid Project identity")
	}
	if err = validateRoleContracts(theoraRoot); err != nil {
		return "", err
	}
	if err = validateSourceCheckout(ctx, gitPath, projectRoot); err != nil {
		return "", err
	}
	return createConfiguration(ctx, setupInputs{
		Git: gitPath, Go: goPath, TheoraRoot: theoraRoot, ProjectRoot: projectRoot, Project: project,
	})
}

type setupInputs struct {
	Git, Go, TheoraRoot, ProjectRoot, Project string
}

func createConfiguration(ctx context.Context, in setupInputs) (string, error) {
	branch, err := git(ctx, in.Git, in.ProjectRoot, "symbolic-ref", "--quiet", "HEAD")
	if err != nil || !strings.HasPrefix(branch, "refs/heads/") {
		return "", errors.New("project HEAD must be a direct, born branch")
	}
	head, err := git(ctx, in.Git, in.ProjectRoot, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return "", errors.New("project HEAD must contain a commit")
	}
	state := filepath.Join(in.TheoraRoot, ".theora")
	configPath, targetPath := setupStatePaths(in.TheoraRoot)
	if err = requireAbsentSetupState(configPath, targetPath); err != nil {
		return "", err
	}
	for _, path := range []string{filepath.Dir(configPath), filepath.Dir(targetPath), filepath.Join(state, "runtime")} {
		if err = os.MkdirAll(path, 0700); err != nil {
			return "", err
		}
	}
	if _, err = git(ctx, in.Git, in.TheoraRoot, "clone", "--bare", "--no-hardlinks", in.ProjectRoot, targetPath); err != nil {
		return "", fmt.Errorf("create integration target: %w", err)
	}
	targetHead, err := git(ctx, in.Git, targetPath, "rev-parse", "--verify", branch)
	if err != nil || targetHead != head {
		return "", errors.New("integration target does not match the source HEAD")
	}
	target, err := studio.PinIntegrationGitTarget(ctx, in.Project+":"+branch, targetPath, branch)
	if err != nil {
		return "", fmt.Errorf("pin integration target: %w", err)
	}
	goPath, err := filepath.Abs(in.Go)
	if err != nil {
		return "", err
	}
	limits := flow.ExecutionLimits{Concurrency: localCapacity}
	config := bridge.LocalAPIConfig{
		Project: flow.ProjectKey(in.Project), Principal: "local-operator", AuthorityRevision: "fresh-clone-bootstrap",
		Mutations: true, Administrator: true, CrewCeiling: limits, ProjectCeiling: limits,
		Development: &bridge.ProjectDevelopmentConfig{
			GitRepository: in.ProjectRoot, RoleContractRepository: in.TheoraRoot,
			WorktreeRoot: filepath.Join(state, "worktrees"), ScratchRoot: filepath.Join(state, "scratch"),
			IntegrationGitTarget: target, GoExecutable: goPath,
		},
	}
	if err = writeConfig(configPath, config); err != nil {
		return "", err
	}
	return configPath, nil
}

func setupStatePaths(theoraRoot string) (string, string) {
	state := filepath.Join(theoraRoot, ".theora")
	return filepath.Join(state, "config", "api-config.json"), filepath.Join(state, "data", "integration.git")
}

func requireAbsentSetupState(configPath, targetPath string) error {
	if _, err := os.Lstat(configPath); err == nil || !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("configuration already exists; inspect it instead of overwriting: %s", configPath)
	}
	if _, err := os.Lstat(targetPath); err == nil || !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("integration target exists without configuration; archive or remove it after inspection: %s", targetPath)
	}
	return nil
}

func physicalDirectory(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	physical, err := filepath.EvalSymlinks(absolute)
	if err != nil || physical != filepath.Clean(absolute) {
		return "", errors.New("existing physical directory required")
	}
	info, err := os.Stat(physical)
	if err != nil || !info.IsDir() {
		return "", errors.New("existing physical directory required")
	}
	return physical, nil
}

func validateSourceCheckout(ctx context.Context, executable, root string) error {
	top, err := git(ctx, executable, root, "rev-parse", "--show-toplevel")
	if err != nil {
		return errors.New("project root must be a Git checkout")
	}
	top, err = physicalDirectory(top)
	if err != nil || top != root {
		return errors.New("project root must be the physical top-level checkout")
	}
	common, err := gitDirectory(ctx, executable, root, "--git-common-dir")
	if err != nil {
		return err
	}
	gitdir, err := gitDirectory(ctx, executable, root, "--absolute-git-dir")
	if err != nil || common != gitdir {
		return errors.New("project root must not be a linked worktree")
	}
	return nil
}

func gitDirectory(ctx context.Context, executable, root, option string) (string, error) {
	path, err := git(ctx, executable, root, "rev-parse", option)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	return physicalDirectory(path)
}

func validateRoleContracts(root string) error {
	roles := crew.DefaultRoles()
	ids := make([]crew.RoleID, 0, len(roles))
	for _, role := range roles {
		ids = append(ids, role.ID)
	}
	if _, err := crew.LoadRoleContracts(root, ids); err != nil {
		return fmt.Errorf("Role contracts: %w", err)
	}
	return nil
}

func git(ctx context.Context, executable, directory string, arguments ...string) (string, error) {
	command := exec.CommandContext(ctx, executable, "-C", directory)
	command.Args = append(command.Args, arguments...)
	var stderr bytes.Buffer
	command.Stderr = &stderr
	output, err := command.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(arguments, " "), err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(string(output)), nil
}

func writeConfig(path string, config bridge.LocalAPIConfig) (err error) {
	file, err := os.CreateTemp(filepath.Dir(path), "api-config-*.tmp")
	if err != nil {
		return err
	}
	temporary := file.Name()
	closed := false
	defer func() {
		if !closed {
			closeErr := file.Close()
			err = errors.Join(err, closeErr)
		}
		if err != nil {
			_ = os.Remove(temporary)
		}
	}()
	if err = file.Chmod(0600); err != nil {
		return err
	}
	encoder := json.NewEncoder(file)
	encoder.SetIndent("", "  ")
	if err = encoder.Encode(config); err != nil {
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	closed = true
	return os.Rename(temporary, path)
}
