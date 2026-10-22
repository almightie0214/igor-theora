package gitops

import (
	"context"
	"errors"
	"os/exec"
	"strings"
)

// Remote names can contain slashes, so splitting a tracking ref is ambiguous.
func (r *Repo) Upstream(ctx context.Context, branch string) (string, bool, error) {
	if strings.HasPrefix(branch, "-") || strings.HasPrefix(branch, "+") {
		return "", false, errors.New("branch starts with an option or force marker")
	}
	if err := r.checkRef(ctx, branch); err != nil {
		return "", false, err
	}
	out, err := r.run(ctx, r.path, nil, nil, "for-each-ref", "--format=%(refname) %(upstream:remotename)", "refs/heads/"+branch)
	if err != nil {
		return "", false, err
	}
	var remote string
	for _, line := range strings.Split(string(out), "\n") {
		ref, name, _ := strings.Cut(line, " ")
		if ref == "refs/heads/"+branch {
			remote = name
		}
	}
	if remote == "" {
		return "", false, nil
	}
	if _, err := r.run(ctx, r.path, nil, nil, "rev-parse", "--verify", "--abbrev-ref", branch+"@{upstream}"); err != nil {
		return "", false, err
	}
	return remote, true, nil
}

// An unborn branch has no ref to query; its remote exists only in configuration.
func (r *Repo) Remote(ctx context.Context, branch string) (string, bool, error) {
	if strings.HasPrefix(branch, "-") || strings.HasPrefix(branch, "+") {
		return "", false, errors.New("branch starts with an option or force marker")
	}
	if err := r.checkRef(ctx, branch); err != nil {
		return "", false, err
	}
	out, err := r.run(ctx, r.path, nil, nil, "config", "--get", "branch."+branch+".remote")
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return "", false, nil
		}
		return "", false, err
	}
	remote := strings.TrimSpace(string(out))
	return remote, remote != "", nil
}

func (r *Repo) TrackingHead(ctx context.Context, remote, branch string) (string, error) {
	if remote == "" || strings.HasPrefix(remote, "-") || strings.ContainsAny(remote, " \t") {
		return "", errors.New("remote name")
	}
	if err := r.checkRef(ctx, branch); err != nil {
		return "", err
	}
	out, err := r.run(ctx, r.path, nil, nil, "rev-parse", "--verify", "--quiet", "refs/remotes/"+remote+"/"+branch)
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return "", nil
		}
		return "", err
	}
	id := strings.TrimSpace(string(out))
	return id, commitID(id)
}

func (r *Repo) PushCommit(ctx context.Context, remote, commit, branch string) error {
	if remote == "" {
		return errors.New("remote is empty")
	}
	if len(commit) != 40 {
		return errors.New("expected a 40-character commit object id")
	}
	if err := commitID(commit); err != nil {
		return err
	}
	if strings.HasPrefix(branch, "-") || strings.HasPrefix(branch, "+") {
		return errors.New("branch starts with an option or force marker")
	}
	if err := r.checkRef(ctx, branch); err != nil {
		return err
	}
	refspec := commit + ":refs/heads/" + branch
	_, err := r.run(ctx, r.path, nil, nil, "push", "--", remote, refspec)
	return err
}
