package gitops

import (
	"context"
	"errors"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
)

func (r *Repo) GitHubRepo(ctx context.Context, remote string) (string, error) {
	if remote == "" || strings.HasPrefix(remote, "-") || strings.ContainsAny(remote, " \t\r\n") {
		return "", errors.New("remote name")
	}
	// 주소 재작성도 네트워크 명령과 같은 system 설정을 읽어야 한다.
	env := []string{"GIT_CONFIG_NOSYSTEM=0"}
	fetch, err := r.run(ctx, r.path, nil, env, "remote", "get-url", "--all", remote)
	if err != nil {
		return "", err
	}
	push, err := r.run(ctx, r.path, nil, env, "remote", "get-url", "--push", "--all", remote)
	if err != nil {
		return "", err
	}
	address := strings.TrimSuffix(strings.TrimSuffix(string(fetch), "\n"), "\r")
	if address == "" || string(fetch) != string(push) || strings.ContainsAny(address, " \t\r\n") {
		return "", errors.New("remote requires one identical lookup and publication URL")
	}
	return githubAddress(address)
}

func githubAddress(address string) (string, error) {
	if strings.HasPrefix(address, "git@") {
		host, path, ok := strings.Cut(strings.TrimPrefix(address, "git@"), ":")
		if !ok {
			return "", errors.New("invalid GitHub address")
		}
		address = "ssh://git@" + host + "/" + path
	}
	u, err := url.Parse(address)
	if err != nil {
		return "", errors.New("invalid GitHub address")
	}
	if err := githubURL(u); err != nil {
		return "", err
	}
	path := strings.TrimSuffix(strings.TrimPrefix(u.Path, "/"), ".git")
	parts := strings.Split(path, "/")
	if len(parts) != 2 || strings.ContainsAny(path, " \\@:#?%\t\r\n") {
		return "", errors.New("GitHub address requires owner and repository")
	}
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return "", errors.New("invalid GitHub repository path")
		}
	}
	return u.Host + "/" + path, nil
}

func githubURL(u *url.URL) error {
	if (u.Scheme != "https" && u.Scheme != "ssh") || u.Host == "" || u.Port() != "" || u.RawQuery != "" || u.Fragment != "" || u.RawPath != "" {
		return errors.New("invalid GitHub address")
	}
	if u.User != nil {
		if _, password := u.User.Password(); password || u.Scheme == "https" {
			return errors.New("GitHub address contains credentials")
		}
	}
	return nil
}

func (r *Repo) RemoteBranchHead(ctx context.Context, remote, branch string) (string, error) {
	if remote == "" || strings.HasPrefix(remote, "-") {
		return "", errors.New("remote name")
	}
	if err := r.checkRef(ctx, branch); err != nil {
		return "", err
	}
	ref := "refs/heads/" + branch
	out, err := r.run(ctx, r.path, nil, nil, "ls-remote", "--", remote, ref)
	if err != nil {
		return "", err
	}
	if len(out) == 0 {
		return "", nil
	}
	fields := strings.Fields(string(out))
	if len(fields) != 2 || fields[1] != ref {
		return "", errors.New("unexpected remote branch response")
	}
	return fields[0], commitID(fields[0])
}

func (r *Repo) FetchPullHead(ctx context.Context, remote string, n int) error {
	if n <= 0 {
		return errors.New("pull number must be positive")
	}
	if remote == "" || strings.HasPrefix(remote, "-") {
		return errors.New("remote name")
	}
	_, err := r.run(ctx, r.path, nil, nil, "fetch", "--", remote, "refs/pull/"+strconv.Itoa(n)+"/head")
	return err
}

func (r *Repo) JoinCommit(ctx context.Context, commit, prior string) (string, error) {
	if err := commitID(commit); err != nil {
		return "", err
	}
	if err := commitID(prior); err != nil {
		return "", err
	}
	out, err := r.run(ctx, r.path, nil, nil, "-c", "user.name=Theora", "-c", "user.email=theora@local", "commit-tree", commit+"^{tree}", "-p", commit, "-p", prior, "-m", "Theora PR update")
	if err != nil {
		return "", err
	}
	id := strings.TrimSpace(string(out))
	return id, commitID(id)
}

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
