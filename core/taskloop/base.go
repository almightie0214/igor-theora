package taskloop

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/snapshot"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/gitops"
)

type baseHeads struct{ Local, Remote string }

func (h baseHeads) parents() []string {
	if h.Remote == "" {
		return []string{h.Local}
	}
	return []string{h.Local, h.Remote}
}

// validateBase returns the commit the local base branch names.
func validateBase(ctx context.Context, g Task) (string, error) {
	if err := gitops.CheckPrograms(ctx, g.Repo); err != nil {
		return "", err
	}
	ref := "refs/heads/" + g.Base
	if _, err := userGit(ctx, g.Repo, nil, nil, "check-ref-format", ref); err != nil {
		return "", err
	}
	out, err := userGit(ctx, g.Repo, nil, nil, "show-ref", "--verify", ref)
	if err != nil {
		if gitops.NotRepository(err) {
			return "", lang.Errorf("Git 저장소가 아니어서 Task를 등록할 수 없음 (%s): %w", g.Repo, err)
		}
		return "", lang.Errorf("로컬 base 브랜치 %q: %w", g.Base, err)
	}
	oid, _, _ := strings.Cut(string(out), " ")
	if err := g.checkExclusions(ctx, oid); err != nil {
		return "", err
	}
	return oid, nil
}
func (g Task) checkExclusions(ctx context.Context, oid string) error {
	if len(g.Exclude) > 0 {
		paths, err := userGit(ctx, g.Repo, nil, nil, "ls-tree", "-rz", "--name-only", oid)
		if err != nil {
			return err
		}
		if err = checkTracked(paths, g.Exclude); err != nil {
			return err
		}
	}
	return nil
}

// userGit runs Git in the user's repository or worktree as the user's Git
// would. Theora's own repositories use localGit instead.
func userGit(ctx context.Context, dir string, env []string, input []byte, args ...string) ([]byte, error) {
	cmd, err := gitops.ProjectCommand(ctx, dir, args...)
	if err != nil {
		return nil, err
	}
	cmd.Env = append(cmd.Env, env...)
	cmd.Stdin = bytes.NewReader(input)
	out, err := cmd.Output()
	if e, ok := errors.AsType[*exec.ExitError](err); ok {
		return out, gitops.CommandError(args, err, e.Stderr)
	}
	return out, err
}

func userValue(ctx context.Context, dir string, args ...string) (string, error) {
	out, err := userGit(ctx, dir, nil, nil, args...)
	return strings.TrimSpace(string(out)), err
}

func userAncestor(ctx context.Context, dir, from, to string) (bool, error) {
	_, err := userGit(ctx, dir, nil, nil, "--no-replace-objects", "merge-base", "--is-ancestor", from, to)
	if e, ok := errors.AsType[*exec.ExitError](err); ok && e.ExitCode() == 1 {
		return false, nil
	}
	return err == nil, err
}

// userIdentity returns the author and committer the user's Git gives in repo,
// as the environment of a commit made for the user. Nothing is stored.
func userIdentity(ctx context.Context, repo string) ([]string, error) {
	var env []string
	for _, role := range []string{"AUTHOR", "COMMITTER"} {
		ident, err := userValue(ctx, repo, "-c", "user.useConfigOnly=true", "var", "GIT_"+role+"_IDENT")
		if err != nil {
			return nil, err
		}
		// NAME <EMAIL> TIMESTAMP ZONE; the commit takes its own time.
		name, rest, ok := strings.Cut(ident, " <")
		email, _, closed := strings.Cut(rest, ">")
		if !ok || !closed {
			return nil, fmt.Errorf("git var GIT_%s_IDENT: unexpected output %q", role, ident)
		}
		env = append(env, "GIT_"+role+"_NAME="+name, "GIT_"+role+"_EMAIL="+email)
	}
	return env, nil
}

// refuseLFS rejects a base whose tree enables Git LFS at any depth: its copy
// would hold pointer files in place of the content. Only an attribute counts:
// a filter=lfs word after a pattern on a line that is not a comment.
func refuseLFS(ctx context.Context, repo, commit string) error {
	const attribute = `^[[:space:]]*[^#[:space:]].*[[:space:]]filter=lfs([[:space:]]|$)`
	out, err := userGit(ctx, repo, nil, nil, "grep", "--no-color", "-l", "-z", "-E", "-e", attribute, commit, "--", ":(glob)**/.gitattributes")
	if e, ok := errors.AsType[*exec.ExitError](err); ok && e.ExitCode() == 1 {
		return nil
	}
	if err != nil {
		return err
	}
	var paths []string
	for match := range strings.SplitSeq(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		_, path, _ := strings.Cut(match, ":")
		paths = append(paths, path)
	}
	return lang.Errorf("이 base는 Git LFS를 써서(%s) Theora가 지원하지 않음", strings.Join(paths, ", "))
}

func (g localGit) value(ctx context.Context, dir string, args ...string) (string, error) {
	out, err := g.run(ctx, dir, nil, args...)
	return strings.TrimSpace(string(out)), err
}

type targetBase struct {
	heads         baseHeads
	local, remote string
	origin        bool
	address       string
}

const originRef = "refs/remotes/origin/"

func hasOrigin(ctx context.Context, repo string) (bool, error) {
	remotes, err := userGit(ctx, repo, nil, nil, "remote")
	return slices.Contains(strings.Split(strings.TrimSpace(string(remotes)), "\n"), "origin"), err
}

func fetchBase(ctx context.Context, repo, base string) error {
	_, err := userGit(ctx, repo, nil, nil, "fetch", "--quiet", "--no-tags", "--no-recurse-submodules", "--refmap=", "origin", "+refs/heads/"+base+":"+originRef+base)
	return err
}

func (r *run) target(ctx context.Context) (targetBase, error) {
	var t targetBase
	repo := r.task.Repo
	local, err := userValue(ctx, repo, "rev-parse", "--verify", "refs/heads/"+r.task.Base)
	if err != nil {
		return t, err
	}
	t.local = local
	t.heads.Local = local
	t.origin, err = hasOrigin(ctx, repo)
	if err != nil || !t.origin {
		return t, err
	}
	t.address, t.remote, err = r.remoteBase(ctx)
	if err != nil || t.local == t.remote {
		return t, err
	}
	behind, err := userAncestor(ctx, repo, t.remote, t.local)
	if err != nil || behind {
		return t, err
	}
	ahead, err := userAncestor(ctx, repo, t.local, t.remote)
	if ahead {
		t.heads.Local = t.remote
	} else {
		t.heads.Remote = t.remote
	}
	return t, err
}

// remoteBase gives where a push goes and the commit of the base branch there, which the repository then holds. Nothing is
// fetched when it already does. An origin that is fetched from elsewhere has to be at the same commit.
func (r *run) remoteBase(ctx context.Context) (address, commit string, err error) {
	repo, tracking := r.task.Repo, originRef+r.task.Base
	address, _, err = gitops.PushAddress(ctx, repo)
	if err != nil {
		return "", "", err
	}
	commit, err = r.readRemote(ctx, address)
	if err != nil {
		return "", "", err
	}
	source, err := userValue(ctx, repo, "remote", "get-url", "--all", "origin")
	if err != nil {
		return "", "", err
	}
	if filepath.Clean(source) == filepath.Clean(address) { // The address of a folder is as this disk writes it.
		if held, err := userValue(ctx, repo, "rev-parse", "--verify", "--quiet", tracking); err == nil && held == commit {
			return address, commit, nil
		}
	}
	if err := fetchBase(ctx, repo, r.task.Base); err != nil {
		return "", "", lang.Errorf("origin의 대상 브랜치를 가져올 수 없습니다")
	}
	fetched, err := userValue(ctx, repo, "rev-parse", "--verify", tracking)
	if err != nil {
		return "", "", err
	}
	if fetched != commit {
		return "", "", lang.Errorf("전송 대상의 브랜치를 확인할 수 없거나 가져온 커밋과 다릅니다")
	}
	return address, commit, nil
}

// A conflicted merge still produces a complete tree, including marker blobs.
func (g localGit) mergeTree(ctx context.Context, dir, base, left, right string) (string, []string, error) {
	args := []string{"merge-tree", "--write-tree", "--name-only", "--no-messages", "-z"}
	if base != "" {
		args = append(args, "--merge-base="+base)
	} else {
		args = append(args, "--allow-unrelated-histories")
	}
	out, err := g.run(ctx, dir, nil, append(args, left, right)...)
	if err != nil {
		e, ok := errors.AsType[*exec.ExitError](err)
		if !ok || e.ExitCode() != 1 {
			return "", nil, err
		}
	}
	rows := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	if rows[0] == "" {
		return "", nil, fmt.Errorf("git merge-tree: missing tree: %w", err)
	}
	return rows[0], rows[1:], nil
}

func (g localGit) commitTree(ctx context.Context, dir, tree, message string, parents ...string) (string, error) {
	args := []string{"commit-tree", tree, "-m", message}
	for _, p := range parents {
		args = append(args, "-p", p)
	}
	return g.value(ctx, dir, args...)
}

func checkTracked(paths []byte, excludes []string) error {
	for path := range strings.SplitSeq(string(paths), "\x00") {
		if path != "" && !snapshot.Covers(excludes, path) {
			return lang.Errorf("Git이 추적하는 %q 파일이나 상위 폴더는 exclude로 제외할 수 없습니다", path)
		}
	}
	return nil
}
func (r *run) checkParents(ctx context.Context, commits ...string) error {
	if len(r.task.Exclude) == 0 {
		return nil
	}
	for _, oid := range slices.Compact(slices.Sorted(slices.Values(commits))) {
		paths, err := r.git.run(ctx, r.exportDir(), nil, "ls-tree", "-rz", "--name-only", oid)
		if err != nil {
			return err
		}
		if err = checkTracked(paths, r.task.Exclude); err != nil {
			return err
		}
	}
	return nil
}
