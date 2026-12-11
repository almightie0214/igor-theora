package taskloop

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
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

func validateBase(ctx context.Context, g Task) error {
	ref := "refs/heads/" + g.Base
	if _, err := userGit(ctx, g.Repo, nil, nil, "check-ref-format", ref); err != nil {
		return err
	}
	if _, err := userGit(ctx, g.Repo, nil, nil, "show-ref", "--verify", "--quiet", ref); err != nil {
		if gitops.NotRepository(err) {
			return fmt.Errorf("Git 저장소가 아니어서 Task를 등록할 수 없음 (%s): %w", g.Repo, err)
		}
		return fmt.Errorf("로컬 base 브랜치 %q: %w", g.Base, err)
	}
	return nil
}

func userGit(ctx context.Context, dir string, env []string, input []byte, args ...string) ([]byte, error) {
	exe, err := gitops.Executable()
	if err != nil {
		return nil, err
	}
	// Some calls write the project's files into Task folders deeper than the project.
	cmd := exec.CommandContext(ctx, exe, append([]string{"-c", gitops.LongPaths}, args...)...)
	cmd.Dir = dir
	cmd.Stdin = bytes.NewReader(input)
	cmd.Env = slices.DeleteFunc(os.Environ(), func(v string) bool {
		k, _, _ := strings.Cut(strings.ToUpper(v), "=")
		return slices.Contains([]string{"GIT_DIR", "GIT_COMMON_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_NAMESPACE"}, k)
	})
	cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	cmd.Env = append(cmd.Env, env...)
	out, err := cmd.Output()
	if e, ok := errors.AsType[*exec.ExitError](err); ok {
		return out, gitops.CommandError(args, err, e.Stderr)
	}
	return out, err
}

func (g localGit) value(ctx context.Context, dir string, args ...string) (string, error) {
	out, err := g.run(ctx, dir, nil, args...)
	return strings.TrimSpace(string(out)), err
}

func (g localGit) ancestor(ctx context.Context, dir, from, to string) (bool, error) {
	_, err := g.run(ctx, dir, nil, "merge-base", "--is-ancestor", from, to)
	if e, ok := errors.AsType[*exec.ExitError](err); ok && e.ExitCode() == 1 {
		return false, nil
	}
	return err == nil, err
}

type targetBase struct {
	heads         baseHeads
	local, remote string
	origin        bool
}

func (r *run) target(ctx context.Context) (targetBase, error) {
	var t targetBase
	repo := r.task.Repo
	local, err := r.git.value(ctx, repo, "rev-parse", "--verify", "refs/heads/"+r.task.Base)
	if err != nil {
		return t, err
	}
	t.local = local
	t.heads.Local = local
	remotes, err := userGit(ctx, repo, nil, nil, "remote")
	if err != nil {
		return t, err
	}
	t.origin = slices.Contains(strings.Split(strings.TrimSpace(string(remotes)), "\n"), "origin")
	if !t.origin {
		return t, nil
	}
	remoteRef := "refs/remotes/origin/" + r.task.Base
	_, err = userGit(ctx, repo, nil, nil, "fetch", "--quiet", "--no-tags", "--no-recurse-submodules", "--refmap=", "origin", "+refs/heads/"+r.task.Base+":"+remoteRef)
	if err != nil {
		return t, ctx.Err()
	}
	t.remote, err = r.git.value(ctx, repo, "rev-parse", "--verify", remoteRef)
	if err != nil || t.local == t.remote {
		return t, err
	}
	behind, err := r.git.ancestor(ctx, repo, t.remote, t.local)
	if err != nil || behind {
		return t, err
	}
	ahead, err := r.git.ancestor(ctx, repo, t.local, t.remote)
	if ahead {
		t.heads.Local = t.remote
	} else {
		t.heads.Remote = t.remote
	}
	return t, err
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
