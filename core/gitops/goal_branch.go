package gitops

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// RemoteHead reads refs/remotes/<remote>/<branch> after a fetch.
func (r *Repo) RemoteHead(ctx context.Context, remote, branch string) (string, error) {
	if remote == "" || strings.HasPrefix(remote, "-") || strings.ContainsAny(remote, " \t") {
		return "", errors.New("remote name")
	}
	if err := r.checkRef(ctx, branch); err != nil {
		return "", err
	}
	out, err := r.run(ctx, r.path, nil, nil, "rev-parse", "--verify", "refs/remotes/"+remote+"/"+branch)
	if err != nil {
		return "", err
	}
	id := strings.TrimSpace(string(out))
	if err := commitID(id); err != nil {
		return "", err
	}
	return id, nil
}

func designGoalID(goal string) error {
	if goal == "" || strings.ContainsAny(goal, "/\\\\ \t\r\n") || strings.HasPrefix(goal, "-") || goal == "." || goal == ".." {
		return errors.New("goal id")
	}
	return nil
}

// PrepareGoalDesign builds an unpublished initial head from the selected commit.
func (r *Repo) PrepareGoalDesign(ctx context.Context, start string) (string, error) {
	if err := commitID(start); err != nil {
		return "", err
	}
	path, err := r.treePath(filepath.Join(r.path, ".theora", "worktrees", "integration"))
	if err != nil {
		return "", err
	}
	if _, err := os.Lstat(path + ".owner"); err == nil {
		if err := r.removeTree(ctx, path, ""); err != nil {
			return "", err
		}
	} else if !os.IsNotExist(err) {
		return "", err
	}
	err = r.createTree(ctx, path, "", "worktree", "add", "--detach", path, start)
	return path, err
}

// CommitGoalDesign writes docs/design/<goal>.md in the integration worktree and commits it.
func (r *Repo) CommitGoalDesign(ctx context.Context, worktree, goal, body string) (string, error) {
	if err := designGoalID(goal); err != nil {
		return "", err
	}
	path, err := r.integrationDesignTree(ctx, worktree)
	if err != nil {
		return "", err
	}
	return r.writeDesignFile(ctx, path, goal, body)
}

func (r *Repo) writeDesignFile(ctx context.Context, path, goal, body string) (string, error) {
	rel := "docs/design/" + goal + ".md"
	if err := r.designIndex(ctx, path, rel); err != nil {
		return "", err
	}
	if err := writeGoalDesign(path, rel, strings.ReplaceAll(body, "\r\n", "\n")); err != nil {
		return "", err
	}
	if _, err := r.run(ctx, path, nil, nil, "add", "--", rel); err != nil {
		return "", err
	}
	return r.commitDesignFile(ctx, path, goal, rel, fmt.Sprintf("%x", sha256.Sum256([]byte(body))))
}

func (r *Repo) commitDesignFile(ctx context.Context, path, goal, rel, hash string) (string, error) {
	status, err := r.run(ctx, path, nil, nil, "status", "--porcelain", "--", rel)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(string(status)) == "" && hash == "" {
		out, err := r.run(ctx, path, nil, nil, "rev-parse", "HEAD")
		return strings.TrimSpace(string(out)), err
	}
	if _, err := r.run(ctx, path, nil, nil, "-c", "user.name=Theora Implementer", "-c", "user.email=theora@local", "commit", "--allow-empty", "-q", "-m", "Design "+goal+"\n\nDesign-Hash: "+hash); err != nil {
		return "", err
	}
	out, err := r.run(ctx, path, nil, nil, "rev-parse", "HEAD")
	return strings.TrimSpace(string(out)), err
}

// LatestDesignHash reads only the most recent exact Design subject. A Task's
// subsequent file edit does not erase publication identity.
func (r *Repo) LatestDesignHash(ctx context.Context, goal, head string) (string, error) {
	if err := designGoalID(goal); err != nil {
		return "", err
	}
	if err := commitID(head); err != nil {
		return "", err
	}
	out, err := r.run(ctx, r.path, nil, nil, "log", "--format=%B%x00", "--extended-regexp", "--grep=^Design "+goal+"$", head, "--")
	if err != nil {
		return "", err
	}
	for _, message := range strings.Split(string(out), "\x00") {
		lines := strings.Split(strings.TrimPrefix(message, "\n"), "\n")
		if lines[0] != "Design "+goal {
			continue
		}
		for _, line := range lines[1:] {
			if hash, ok := strings.CutPrefix(line, "Design-Hash: "); ok {
				return hash, nil
			}
		}
		return "", nil // Never use an older publication's hash.
	}
	return "", nil
}

// Root confines operations even if a path changes after inspection. Replacing
// the file also avoids truncating an existing hard link or a swapped symlink.
func writeGoalDesign(path, rel, body string) error {
	root, err := os.OpenRoot(path)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, dir := range []string{"docs", "docs/design"} {
		info, err := root.Lstat(dir)
		if os.IsNotExist(err) {
			err = root.Mkdir(dir, 0700)
		} else if err == nil && !info.IsDir() {
			return errors.New("design parent must be a directory without links")
		}
		if err != nil {
			return err
		}
	}
	info, err := root.Lstat(rel)
	if err == nil && !info.Mode().IsRegular() {
		return errors.New("design file must be regular without links")
	}
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	const draft = "docs/design/.goal-design-new"
	file, err := root.OpenFile(draft, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(draft)
	_, writeErr := file.WriteString(body)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return root.Rename(draft, rel)
}

func (r *Repo) integrationDesignTree(ctx context.Context, worktree string) (string, error) {
	path, err := r.treePath(worktree)
	if err != nil {
		return "", err
	}
	if filepath.Base(path) != "integration" {
		return "", errors.New("design commit requires the integration worktree")
	}
	if err := r.ownedTree(ctx, path, ""); err != nil {
		return "", err
	}
	return path, nil
}

func (r *Repo) designIndex(ctx context.Context, path, rel string) error {
	out, err := r.run(ctx, path, nil, nil, "--literal-pathspecs", "ls-files", "--stage", "-z", "--", "docs", "docs/design", rel)
	if err != nil {
		return err
	}
	for _, entry := range nulNames(out) {
		header, name, _ := strings.Cut(entry, "\t")
		if name != "docs" && name != "docs/design" && name != rel {
			continue
		}
		if strings.HasPrefix(header, "120000 ") {
			return errors.New("design path must not contain tracked links")
		}
	}
	return nil
}
