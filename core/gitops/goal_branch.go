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

// GoalBranch is refs/heads/goal/<id>. The theora/ prefix belongs to task refs.
func GoalBranch(goal string) (string, error) {
	if goal == "" || strings.Contains(goal, "/") || strings.ContainsAny(goal, " \t") || strings.HasPrefix(goal, "-") {
		return "", errors.New("goal id")
	}
	name := "goal/" + goal
	if err := goalBranchName(name); err != nil {
		return "", err
	}
	return name, nil
}

func goalBranchName(branch string) error {
	if branch == "" || strings.HasPrefix(branch, "-") || strings.ContainsAny(branch, " \t") {
		return errors.New("goal branch name")
	}
	if branch == "theora" || strings.HasPrefix(branch, "theora/") {
		return errors.New("goal branch overlaps task refs")
	}
	return nil
}

// CreateGoalBranch creates refs/heads/<branch> at commit when the branch is absent.
// An existing branch is left unchanged. Names under theora/ are rejected.
func (r *Repo) CreateGoalBranch(ctx context.Context, branch, commit string) (string, error) {
	if err := goalBranchName(branch); err != nil {
		return "", err
	}
	if err := r.checkRef(ctx, branch); err != nil {
		return "", err
	}
	if err := commitID(commit); err != nil {
		return "", err
	}
	head, ok, err := r.BranchHead(ctx, branch)
	if err != nil || ok {
		return head, err
	}
	if _, err := r.run(ctx, r.path, nil, nil, "branch", branch, commit); err != nil {
		return "", err
	}
	return commit, nil
}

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

// CasBranch moves refs/heads/<branch> only when it still points at expected.
// Goal branches are not checked out, so this does not touch a working tree.
func (r *Repo) CasBranch(ctx context.Context, branch, next, expected string) error {
	if err := r.checkRef(ctx, branch); err != nil {
		return err
	}
	repo, err := r.WithBranch(ctx, branch)
	if err != nil {
		return err
	}
	if err := repo.requireForward(ctx, next, expected); err != nil {
		return err
	}
	_, err = r.run(ctx, r.path, nil, nil, "update-ref", "refs/heads/"+branch, next, expected)
	if err == nil {
		return nil
	}
	actual, ok, readErr := r.BranchHead(ctx, branch)
	if readErr != nil {
		return errors.Join(err, readErr)
	}
	if ok && actual != expected {
		return &ErrBranchMoved{Actual: actual}
	}
	return err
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
	if _, err := GoalBranch(goal); err != nil {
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
	if _, err := GoalBranch(goal); err != nil {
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

// GoalDesignBase reports whether this Goal wrote a design after branching from main.
// A matching subject already on main does not belong to this Goal's branch.
// main is the landing snapshot, or a project branch whose cached upstream head
// is used by the engine without fetching or moving the user's checkout.
func (r *Repo) GoalDesignBase(ctx context.Context, goal, head, main string) (string, bool, error) {
	if _, err := GoalBranch(goal); err != nil {
		return "", false, err
	}
	if err := commitID(head); err != nil {
		return "", false, err
	}
	if err := revisionArgument(main); err != nil {
		return "", false, err
	}
	// Exclude inherited project-branch history before consulting publication
	// metadata. An unowned file needs no upstream, even when main has a Design
	// commit with this Goal's subject.
	base, _, err := r.MergeBase(ctx, head, main)
	if err != nil {
		return "", false, err
	}
	written, err := r.hasGoalDesign(ctx, goal, base+".."+head)
	if err != nil || !written || commitID(main) == nil {
		return base, written, err
	}
	// Local main can be behind the fetched main used by prepare. Its range can
	// include inherited remote commits, so use that snapshot before any reset.
	main, err = r.goalDesignMain(ctx, main)
	if err != nil {
		return "", false, err
	}
	base, _, err = r.MergeBase(ctx, head, main)
	if err != nil {
		return "", false, err
	}
	written, err = r.hasGoalDesign(ctx, goal, base+".."+head)
	return base, written, err
}

func (r *Repo) hasGoalDesign(ctx context.Context, goal, revision string) (bool, error) {
	out, err := r.run(ctx, r.path, nil, nil, "log", "--format=%s", "--fixed-strings", "--grep=Design "+goal, revision, "--")
	if err != nil {
		return false, err
	}
	for _, subject := range strings.Split(string(out), "\n") {
		if subject == "Design "+goal {
			return true, nil
		}
	}
	return false, nil
}

func (r *Repo) goalDesignMain(ctx context.Context, main string) (string, error) {
	if commitID(main) == nil {
		return main, nil
	}
	remote, ok, err := r.Upstream(ctx, main)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", errors.New("Goal design requires the project branch upstream")
	}
	return r.RemoteHead(ctx, remote, main)
}

// ResetGoalDesign restores the branch-point contents, deleting a file that was
// introduced by the Goal when the branch point has no such file.
func (r *Repo) ResetGoalDesign(ctx context.Context, worktree, goal, base string) (string, error) {
	if _, err := GoalBranch(goal); err != nil {
		return "", err
	}
	path, err := r.integrationDesignTree(ctx, worktree)
	if err != nil {
		return "", err
	}
	rel := "docs/design/" + goal + ".md"
	body, err := r.FileAt(ctx, base, rel)
	if err == nil {
		return r.writeDesignFile(ctx, path, goal, string(body))
	}
	if !errors.Is(err, ErrFileNotFound) {
		return "", err
	}
	if err := r.designIndex(ctx, path, rel); err != nil {
		return "", err
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return "", err
	}
	err = root.Remove(rel)
	closeErr := root.Close()
	if err != nil && !os.IsNotExist(err) {
		return "", errors.Join(err, closeErr)
	}
	if closeErr != nil {
		return "", closeErr
	}
	if os.IsNotExist(err) {
		return r.commitDesignFile(ctx, path, goal, rel, "")
	}
	if _, err := r.run(ctx, path, nil, nil, "add", "--", rel); err != nil {
		return "", err
	}
	return r.commitDesignFile(ctx, path, goal, rel, "")
}

// designIndex rejects tracked links even on checkouts with core.symlinks=false.
// Such entries look like ordinary files to the filesystem, but are still links
// in the design's source tree and must not be replaced with design contents.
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
