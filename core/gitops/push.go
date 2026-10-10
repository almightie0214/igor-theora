package gitops

import (
	"context"
	"errors"
	"strings"
)

// Upstream returns the configured remote for a branch with a resolvable upstream.
// Remote names are read from Git rather than split from the tracking ref: a
// remote name can itself contain slashes, and a local upstream uses remote ".".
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

// Git for Windows installs its credential manager in the system gitconfig,
// which the protected environment hides. Only publication reads it back.
var pushEnvironment = []string{"GIT_CONFIG_NOSYSTEM=0"}

// Push publishes the integration branch without force, using the user's Git
// credentials and the same protected environment and disabled hooks as local Git.
func (r *Repo) Push(ctx context.Context, remote, branch string) error {
	if remote == "" {
		return errors.New("remote is empty")
	}
	if strings.HasPrefix(branch, "-") || strings.HasPrefix(branch, "+") {
		return errors.New("branch starts with an option or force marker")
	}
	if err := r.checkRef(ctx, branch); err != nil {
		return err
	}
	_, err := r.run(ctx, r.path, nil, pushEnvironment, "push", "--", remote, branch)
	return err
}

// PushSetUpstream publishes branch and records it as the upstream of that remote.
func (r *Repo) PushSetUpstream(ctx context.Context, remote, branch string) error {
	if remote == "" {
		return errors.New("remote is empty")
	}
	if strings.HasPrefix(branch, "-") || strings.HasPrefix(branch, "+") {
		return errors.New("branch starts with an option or force marker")
	}
	if err := r.checkRef(ctx, branch); err != nil {
		return err
	}
	_, err := r.run(ctx, r.path, nil, pushEnvironment, "push", "-u", "--", remote, branch)
	return err
}

// PushCommit publishes an exact commit to a remote branch without a local ref.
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
	_, err := r.run(ctx, r.path, nil, pushEnvironment, "push", "--", remote, refspec)
	return err
}
