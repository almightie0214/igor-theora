package gitops

import (
	"context"
	"errors"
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
	origin := filepath.Join(path, ".theora", "origin.git")
	if err := r.localOriginBare(ctx, origin); err != nil {
		return false, err
	}
	if err := r.localOriginRemote(ctx, origin); err != nil {
		return false, err
	}
	head, err := r.localOriginHead(ctx, branch)
	if err != nil || head == "" {
		return false, err
	}
	if err := r.PushCommit(ctx, "theora-local", head, branch); err != nil {
		return false, err
	}
	if _, err := r.Fetch(ctx, "theora-local", branch); err != nil {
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

func (r *Repo) localOriginBare(ctx context.Context, origin string) error {
	if _, err := os.Stat(origin); os.IsNotExist(err) {
		if err := os.MkdirAll(filepath.Dir(origin), 0700); err != nil {
			return err
		}
		_, err = r.run(ctx, r.path, nil, nil, "init", "--bare", origin)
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
