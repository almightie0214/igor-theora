package gitops

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

func (r *Repo) AttachLocalOrigin(ctx context.Context, project, branch string) (bool, error) {
	if err := r.checkRef(ctx, branch); err != nil {
		return false, err
	}
	path, err := physicalPath(project)
	if err != nil {
		return false, err
	}
	if !samePath(path, r.path) {
		return false, errors.New("local origin requires the project repository")
	}
	origin, err := localOriginPath(path)
	if err != nil {
		return false, err
	}
	if err := r.localOriginBare(ctx, origin); err != nil {
		return false, err
	}
	// Re-resolve after creating it so a link placed in the window cannot redirect the push.
	if origin, err = localOriginPath(path); err != nil {
		return false, err
	}
	if err := r.localOriginRemote(ctx, origin); err != nil {
		return false, err
	}
	head, err := r.localOriginHead(ctx, branch)
	if err != nil || head == "" {
		return false, err
	}
	if err := r.publishFirstHead(ctx, branch, head); err != nil {
		return false, err
	}
	if _, err := r.run(ctx, r.path, nil, nil, "config", "branch."+branch+".merge", "refs/heads/"+branch); err != nil {
		return false, err
	}
	// The remote key marks completion so interruption before it can be retried.
	if _, err := r.run(ctx, r.path, nil, nil, "config", "branch."+branch+".remote", "theora-local"); err != nil {
		return false, err
	}
	slog.Info("upstream: theora-local (created)", "project", path)
	return true, nil
}

// The first head is the engine's integrated commit or the local branch, and the remote-tracking ref proves it arrived.
func (r *Repo) publishFirstHead(ctx context.Context, branch, head string) error {
	if err := r.PushCommit(ctx, "theora-local", head, branch); err != nil {
		return err
	}
	if _, err := r.Fetch(ctx, "theora-local", branch); err != nil {
		return err
	}
	tracking, err := r.RemoteHead(ctx, "theora-local", branch)
	if err != nil {
		return fmt.Errorf("theora-local tracking ref: %w", err)
	}
	if tracking != head {
		return fmt.Errorf("theora-local tracks %s, not the first head %s", tracking, head)
	}
	return nil
}

// A link would put the engine's origin outside the project, so both parts must be real directories.
func localOriginPath(project string) (string, error) {
	theora := filepath.Join(project, ".theora")
	origin := filepath.Join(theora, "origin.git")
	for _, dir := range []string{theora, origin} {
		if err := localOriginPart(project, dir); err != nil {
			return "", err
		}
	}
	return origin, nil
}

// Both the kind and the resolved path are checked: not every reparse point reports a link mode.
func localOriginPart(project, dir string) error {
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s must be a directory, not a link", filepath.Base(dir))
	}
	physical, err := physicalPath(dir)
	if err != nil {
		return err
	}
	if rel, err := filepath.Rel(project, physical); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("%s resolves outside the project", filepath.Base(dir))
	}
	return nil
}

func (r *Repo) localOriginBare(ctx context.Context, origin string) error {
	format, err := r.run(ctx, r.path, nil, nil, "rev-parse", "--show-object-format")
	if err != nil {
		return err
	}
	objectFormat := strings.TrimSpace(string(format))
	if _, err := os.Stat(origin); os.IsNotExist(err) {
		if err := os.MkdirAll(filepath.Dir(origin), 0700); err != nil {
			return err
		}
		_, err = r.run(ctx, r.path, nil, nil, "init", "--bare", "--object-format="+objectFormat, origin)
		return err
	} else if err != nil {
		return err
	}
	out, err := r.run(ctx, origin, nil, nil, "rev-parse", "--is-bare-repository")
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(out)) != "true" {
		return errors.New("local origin must be a bare repository")
	}
	out, err = r.run(ctx, origin, nil, nil, "rev-parse", "--show-object-format")
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(out)) != objectFormat {
		return errors.New("local origin object format differs from project")
	}
	return nil
}

func (r *Repo) localOriginRemote(ctx context.Context, origin string) error {
	out, err := r.run(ctx, r.path, nil, nil, "remote")
	if err != nil {
		return err
	}
	if !slices.Contains(strings.Fields(string(out)), "theora-local") {
		if _, err := r.run(ctx, r.path, nil, nil, "remote", "add", "theora-local", origin); err != nil {
			return err
		}
	}
	remote := "theora-local"
	env := []string{"GIT_CONFIG_NOSYSTEM=0"}
	fetch, err := r.run(ctx, r.path, nil, env, "remote", "get-url", "--all", remote)
	if err != nil {
		return err
	}
	push, err := r.run(ctx, r.path, nil, env, "remote", "get-url", "--push", "--all", remote)
	if err != nil {
		return err
	}
	address := strings.TrimSuffix(strings.TrimSuffix(string(fetch), "\n"), "\r")
	if address != origin || string(fetch) != string(push) {
		return errors.New("theora-local points to another address")
	}
	return nil
}

func (r *Repo) localOriginHead(ctx context.Context, branch string) (string, error) {
	out, err := r.run(ctx, r.path, nil, nil, "rev-parse", "--verify", "--quiet", "refs/theora/"+branch+"^{commit}")
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 {
			return "", err
		}
		head, _, err := r.BranchHead(ctx, branch)
		return head, err
	}
	head := strings.TrimSpace(string(out))
	return head, commitID(head)
}
