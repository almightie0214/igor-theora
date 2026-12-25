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

func (f localFolder) previewCheckout(ctx context.Context, tmp, shadow, from, to string) (string, error) {
	git := func(args ...string) error {
		_, err := f.copyGit(ctx, shadow, filepath.Join(tmp, "preview-index"), nil, args...)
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
	s, err := snapshot.Open(ctx, shadow, f.store, f.ref+"-checkout", nil)
	if err != nil {
		return "", err
	}
	return s.Snapshot(ctx)
}

func (f localFolder) changeIndex(ctx context.Context, p localUpdate, reverse bool, exclude ...string) error {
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
	patch, err := f.git.run(ctx, f.objects, nil, args...)

	if err != nil {
		return err
	}
	_, err = userGit(ctx, p.Dir, nil, patch, "apply", "--cached", "--binary", "--whitespace=nowarn", "--allow-empty", "-")
	return err
}

func (f localFolder) journal() string { return filepath.Join(f.scratch, "worktree-update.json") }

func (r *run) localAllowed() error {
	if r.recovering() {
		return nil
	}
	return r.opts.budget.allowed()
}

// apply can be undone from the journal until it is through. What settle fails to write down stays to be done with the journal.
func (f localFolder) apply(ctx context.Context, p localUpdate, s *snapshot.Repo) error {
	if err := f.allowed(); err != nil {
		return err
	}
	current, err := userValue(ctx, p.Dir, "write-tree")
	if err != nil {
		return err
	}
	if current != p.Index {
		return snapshot.Changed{}
	}
	if err = jsonFile(f.journal(), p); err != nil {
		return err
	}
	err = s.Transition(ctx, p.Before, p.After, false)
	if _, changed := errors.AsType[snapshot.Changed](err); changed {
		if e := os.Remove(f.journal()); e != nil {
			return e
		}
		return err
	}
	if err == nil {
		err = f.changeIndex(ctx, p, false)
	}
	if err == nil {
		err = f.advance(ctx, p, s)
	}
	if err != nil {
		if undo := f.recover(context.WithoutCancel(ctx)); undo != nil {
			return lang.Errorf("로컬 갱신 실패 (%v), 복구 실패: %v", err, undo) // The journal waits for it: nothing is to be tried again.
		}
		return err
	}
	if f.settle != nil {
		if err = f.settle(p); err != nil {
			return err
		}
	}
	return os.Remove(f.journal())
}

// merged tells the hooks of the person that new commits came.
func (f localFolder) merged(ctx context.Context) {
	if _, err := userGit(ctx, f.dir, nil, nil, "hook", "run", "--ignore-missing", "post-merge", "--", "0"); err != nil {
		fmt.Fprintln(f.progress, err)
	}
}

func (f localFolder) advance(ctx context.Context, p localUpdate, s *snapshot.Repo) error {
	current, err := s.Snapshot(ctx)
	if err != nil {
		return err
	}
	if err = s.Same(ctx, current, p.After); err != nil {
		return err
	}
	index, err := userValue(ctx, p.Dir, "write-tree")
	if err != nil {
		return err
	}
	if index != p.NewIndex {
		return snapshot.Changed{}
	}
	_, branch, err := checkoutHead(ctx, p.Dir)
	if err != nil {
		return err
	}
	if branch != f.branch {
		return lang.Errorf("실제 폴더의 checkout 브랜치 변경됨")
	}
	if p.Commit == p.Base {
		return nil
	}
	_, err = userGit(ctx, p.Dir, nil, nil, "update-ref", branch, p.Commit, p.Base)
	return err
}

// recover undoes an update that did not get through.
func (f localFolder) recover(ctx context.Context) error {
	data, err := os.ReadFile(f.journal())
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
	if branch != f.branch {
		return lang.Errorf("복구할 worktree의 브랜치가 변경됨")
	}
	if head == p.Base {
		s, err := snapshot.Open(ctx, p.Dir, f.store, f.ref+"-checkout", p.Excludes)
		if err != nil {
			return err
		}
		if err = s.Transition(ctx, p.After, p.Before, true); err != nil {
			return err
		}
		if err = f.restoreIndex(ctx, p); err != nil {
			return err
		}
	} else if head != p.Commit {
		return lang.Errorf("로컬 갱신 중 %s 변경됨: %s", strings.TrimPrefix(branch, "refs/heads/"), head)
	}
	return os.Remove(f.journal())
}

func (f localFolder) restoreIndex(ctx context.Context, p localUpdate) error {
	current, err := userValue(ctx, p.Dir, "write-tree")
	if err != nil || current == p.Index {
		return err
	}
	if current == p.NewIndex {
		return f.changeIndex(ctx, p, true)
	}
	// Another git add may have happened since publication. Keep those paths.
	if err = f.git.fetch(ctx, f.objects, p.Dir, current); err != nil {
		return err
	}
	changed, err := f.git.run(ctx, f.objects, nil, "diff", "--name-only", "--no-renames", "-z", p.NewIndex, current, "--")
	if err != nil {
		return err
	}
	names := strings.Split(strings.TrimSuffix(string(changed), "\x00"), "\x00")
	return f.changeIndex(ctx, p, true, names...)
}
