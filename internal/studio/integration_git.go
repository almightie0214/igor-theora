package studio

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
)

func integrationRepositoryIdentity(ctx context.Context, repository string) (string, error) {
	bare, err := worktreeCommand(ctx, repository, "rev-parse", "--is-bare-repository")
	if err != nil {
		return "", err
	}
	if bare != "true" {
		return ObserveSourceRepositoryIdentity(ctx, repository)
	}
	common, err := gitPhysicalPath(ctx, repository, "--git-common-dir")
	if err != nil || common != repository {
		return "", errors.New("physical bare common directory required")
	}
	return integrationDirectoryIdentity(repository)
}

func validateIntegrationGitRepository(ctx context.Context, target IntegrationGitTarget) error {
	path, err := physicalDirectory(target.GitRepository)
	if err != nil || path != target.GitRepository {
		return errors.New("pinned physical integration repository required")
	}
	identity, err := integrationRepositoryIdentity(ctx, path)
	if err != nil || target.Identity == "" || identity != target.Identity || target.Kind != "local" || target.RepositoryRefKey == "" {
		return errors.New("pinned integration repository identity changed or missing")
	}
	return nil
}
func validateIntegrationRepository(ctx context.Context, target IntegrationGitTarget) error {
	if err := validateIntegrationGitRepository(ctx, target); err != nil {
		return err
	}
	if err := validateIntegrationCheckoutFence(target); err != nil {
		return err
	}
	if !strings.HasPrefix(target.BranchRef, "refs/heads/") {
		return errors.New("full integration branch required")
	}
	if _, err := worktreeCommand(ctx, target.GitRepository, "check-ref-format", target.BranchRef); err != nil {
		return err
	}
	return integrationDirectRef(ctx, target)
}

func integrationDirectRef(ctx context.Context, target IntegrationGitTarget) error {
	cmd := newWorktreeGitCommand(ctx, target.GitRepository, "symbolic-ref", "--quiet", "--no-recurse", target.BranchRef)
	_, err := runWorktreeGit(cmd)
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		return errors.New("integration target must be a direct branch")
	}
	return nil
}

// updateIntegrationRef keeps Git's lock through direct-ref inspection. no-deref
// alone accepts a same-H symbolic ref and replaces it, so a preflight inspection
// is insufficient. All cooperating Git writers are fenced by prepare's lock.
func updateIntegrationRef(ctx context.Context, c PublishIntegrationCommand) (raw string, err error) {
	release, err := acquireIntegrationCheckoutFence(c)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, release()) }()
	if err = switchIntegrationBranch(ctx, c.IntegrationGitTarget, c.ValidateAuthority); err != nil {
		return "", err
	}
	cmd := newWorktreeGitCommand(ctx, c.IntegrationGitTarget.GitRepository, "-c", "core.fsync=loose-object,reference", "-c", "core.fsyncMethod=fsync", "update-ref", "--stdin")
	var diagnostic bytes.Buffer
	cmd.Stderr = &diagnostic
	input, err := cmd.StdinPipe()
	if err != nil {
		return "", err
	}
	defer input.Close()
	output, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	defer output.Close()
	if err = cmd.Start(); err != nil {
		return "", err
	}
	// EOF aborts an uncommitted transaction. Always reap before returning evidence.
	reader := bufio.NewReader(output)
	err = runIntegrationTransaction(ctx, c, input, reader)
	input.Close()
	waitErr := cmd.Wait()
	return strings.TrimSpace(diagnostic.String()), errors.Join(err, waitErr)
}

func runIntegrationTransaction(ctx context.Context, c PublishIntegrationCommand, input io.Writer, output *bufio.Reader) error {
	if err := integrationTransactionStep(input, output, "start\n", "start: ok\n"); err != nil {
		return err
	}
	prepare := "option no-deref\nupdate " + c.IntegrationGitTarget.BranchRef + " " + c.Admission.Commit + " " + c.Admission.Head + "\nprepare\n"
	if err := integrationTransactionStep(input, output, prepare, "prepare: ok\n"); err != nil {
		return err
	}
	if err := validateIntegrationGitRepository(ctx, c.IntegrationGitTarget); err != nil {
		return err
	}
	if err := integrationDirectRef(ctx, c.IntegrationGitTarget); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if c.ValidateAuthority != nil {
		if err := c.ValidateAuthority(ctx); err != nil {
			return err
		}
	}
	release, err := prepareIntegrationProjectCheckout(ctx, c)
	if err != nil {
		return err
	}
	err = integrationTransactionStep(input, output, "commit\n", "commit: ok\n")
	return errors.Join(err, release())
}

func integrationTransactionStep(input io.Writer, output *bufio.Reader, command, expected string) error {
	if _, err := io.WriteString(input, command); err != nil {
		return err
	}
	line, err := output.ReadString('\n')
	if err != nil {
		return err
	}
	if line != expected {
		return fmt.Errorf("unexpected integration transaction acknowledgement: %q", line)
	}
	return nil
}
