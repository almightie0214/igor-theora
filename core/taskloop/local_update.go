package taskloop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/snapshot"
)

// Both raw byte trees are durable before any human file is touched. The index
// trees are canonical Git blobs and may differ from those raw bytes.
type localUpdate struct {
	Dir, Base, Commit, Before, After, Index, NewIndex string
	Excludes                                          []string
}

func (r *run) previewCheckout(ctx context.Context, dir, tmp, shadow, from, to string) (string, error) {
	git := func(args ...string) error {
		_, err := r.copyGit(ctx, dir, shadow, filepath.Join(tmp, "preview-index"), args...)
		return err
	}
	if err := git("read-tree", from); err != nil {
		return "", err
	}
	// The copy holds no submodule repository; a gitlink there would never refresh.
	if err := git("update-index", "--ignore-submodules", "--refresh"); err != nil {
		return "", err
	}
	if err := git("read-tree", "-m", "-u", from, to); err != nil {
		return "", err
	}
	s, err := snapshot.Open(ctx, shadow, r.storeDir(), r.ref+"-checkout", nil)
	if err != nil {
		return "", err
	}
	return s.Snapshot(ctx)
}

func (r *run) changeIndex(ctx context.Context, p localUpdate, reverse bool, exclude ...string) error {
	from, to := p.Index, p.NewIndex
	if reverse {
		from, to = to, from
	}
	if from == to {
		return nil
	}
	args := []string{"diff", "--binary", "--full-index", "--no-ext-diff", "--no-textconv", "--no-renames", "--src-prefix=a/", "--dst-prefix=b/", from, to, "--"}
	for _, name := range exclude {
		args = append(args, ":(top,literal,exclude)"+name)
	}
	patch, err := r.git.run(ctx, r.exportDir(), nil, args...)

	if err != nil {
		return err
	}
	_, err = userGit(ctx, p.Dir, nil, patch, "apply", "--cached", "--binary", "--whitespace=nowarn", "--allow-empty", "-")
	return err
}

func (r *run) journal() string { return filepath.Join(r.dir, "worktree-update.json") }
func (r *run) localAllowed() error {
	if r.recovering() {
		return nil
	}
	return r.opts.budget.allowed()
}
func (r *run) applyLocal(ctx context.Context, p localUpdate, s *snapshot.Repo) error {
	if err := r.localAllowed(); err != nil {
		return err
	}
	current, err := userValue(ctx, p.Dir, "write-tree")
	if err != nil {
		return err
	}
	if current != p.Index {
		return snapshot.ErrWorktreeChanged
	}
	if err = jsonFile(r.journal(), p); err != nil {
		return err
	}
	if err = s.Transition(ctx, p.Before, p.After, false); errors.Is(err, snapshot.ErrWorktreeChanged) {
		if e := os.Remove(r.journal()); e != nil {
			return e
		}
		return err
	}
	if err == nil {
		err = r.changeIndex(ctx, p, false)
	}
	if err == nil {
		err = r.advanceFolder(ctx, p, s)
	}
	if err != nil {
		if undo := r.recoverLocal(context.WithoutCancel(ctx)); undo != nil {
			return lang.Errorf("로컬 갱신 실패 (%v), 복구 실패: %w", err, undo)
		}
		return err
	}
	if err = os.Remove(r.journal()); err != nil {
		return err
	}
	_, err = userGit(ctx, p.Dir, nil, nil, "hook", "run", "--ignore-missing", "post-merge", "--", "0")
	if err != nil {
		fmt.Fprintln(r.opts.Progress, err)
	}
	return nil
}

func (r *run) advanceFolder(ctx context.Context, p localUpdate, s *snapshot.Repo) error {
	current, err := s.Snapshot(ctx)
	if err != nil {
		return err
	}
	trees, err := s.TreeIDs(ctx, current, p.After)
	if err != nil {
		return err
	}
	index, err := userValue(ctx, p.Dir, "write-tree")
	if err != nil {
		return err
	}
	if trees[0] != trees[1] || index != p.NewIndex {
		return snapshot.ErrWorktreeChanged
	}
	branch, err := userValue(ctx, p.Dir, "symbolic-ref", "HEAD")
	if err != nil {
		return err
	}
	if branch != "refs/heads/"+r.task.Base {
		return lang.Errorf("실제 폴더의 checkout 브랜치 변경됨")
	}
	_, err = userGit(ctx, p.Dir, nil, nil, "update-ref", branch, p.Commit, p.Base)
	return err
}

func (r *run) recoverLocal(ctx context.Context) error {
	data, err := os.ReadFile(r.journal())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var p localUpdate
	if err = json.Unmarshal(data, &p); err != nil {
		return err
	}
	head, branch, err := checkoutHead(ctx, p.Dir)
	if err != nil {
		return err
	}
	if branch != "refs/heads/"+r.task.Base {
		return lang.Errorf("복구할 worktree의 브랜치가 변경됨")
	}
	if head == p.Base {
		s, err := snapshot.Open(ctx, p.Dir, r.storeDir(), r.ref+"-checkout", p.Excludes)
		if err != nil {
			return err
		}
		if err = s.Transition(ctx, p.After, p.Before, true); err != nil {
			return err
		}
		if err = r.restoreIndex(ctx, p); err != nil {
			return err
		}
	} else if head != p.Commit {
		return lang.Errorf("로컬 갱신 중 %s 변경됨: %s", strings.TrimPrefix(branch, "refs/heads/"), head)
	}
	return os.Remove(r.journal())
}

func (r *run) restoreIndex(ctx context.Context, p localUpdate) error {
	current, err := userValue(ctx, p.Dir, "write-tree")
	if err != nil || current == p.Index {
		return err
	}
	if current == p.NewIndex {
		return r.changeIndex(ctx, p, true)
	}
	// Another git add may have happened since publication. Keep those paths.
	if err = r.git.fetch(ctx, r.exportDir(), p.Dir, current); err != nil {
		return err
	}
	changed, err := r.git.run(ctx, r.exportDir(), nil, "diff", "--name-only", "--no-renames", "-z", p.NewIndex, current, "--")
	if err != nil {
		return err
	}
	names := strings.Split(strings.TrimSuffix(string(changed), "\x00"), "\x00")
	return r.changeIndex(ctx, p, true, names...)
}
