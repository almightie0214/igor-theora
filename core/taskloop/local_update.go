package taskloop

import (
	"bytes"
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

// read gives the trees of what is staged in the folder and of its files, without those that Git ignores and without other
// repositories that lie in there. It writes nothing there, for the user's Git gets an index and a store of its own. "git add"
// would do in one call, but it has Git look into submodules, whose settings may name programs that a model wrote down.
func (f localFolder) read(ctx context.Context) (index, files string, err error) {
	place, err := userValue(ctx, f.dir, "rev-parse", "--path-format=absolute", "--git-path", "index")
	if err != nil {
		return "", "", err
	}
	own := filepath.Join(f.scratch, "read-index")
	if err := copyIndex(place, own); err != nil {
		return "", "", err
	}
	tree := func() (string, error) {
		out, err := f.copyGit(ctx, f.dir, own, nil, "write-tree")
		return strings.TrimSpace(string(out)), err
	}
	if index, err = tree(); err != nil {
		return "", "", err
	}
	changed, err := f.copyGit(ctx, f.dir, own, nil, "status", "--porcelain", "-z", "--no-renames", "--untracked-files=all", "--ignore-submodules=dirty")
	if err != nil {
		return "", "", err
	}
	var names bytes.Buffer
	for row := range bytes.SplitSeq(changed, []byte{0}) {
		if len(row) > 3 && row[1] != ' ' && !bytes.HasSuffix(row, []byte("/")) { // The slash ends the name of a repository.
			names.Write(append(row[3:], 0))
		}
	}
	if _, err := f.copyGit(ctx, f.dir, own, names.Bytes(), "update-index", "--add", "--remove", "--replace", "-z", "--stdin"); err != nil {
		return "", "", err
	}
	files, err = tree()
	return index, files, err
}

// copyIndex copies an index with its time. Git reads a file again when it is as new as the index, for its size and time
// alone do not tell whether it changed since. A newer copy would have such a change pass for none.
func copyIndex(from, to string) error {
	info, err := os.Stat(from)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	if err := os.WriteFile(to, data, 0o600); err != nil {
		return err
	}
	return os.Chtimes(to, info.ModTime(), info.ModTime())
}

// result gives the snapshot of what the folder holds once it has the files of another tree. It looks at no more than those that
// differ, and the user's Git writes them as it would there, with its filters and line ends.
func (f localFolder) result(ctx context.Context, tmp string, b folderBackup, from, to string) (id string, err error) {
	gone, come, err := f.differ(ctx, from, to)
	if err != nil || len(gone)+len(come) == 0 {
		return b.raw, err
	}
	if err := f.known(ctx, tmp, b, from, gone); err != nil {
		return "", err
	}
	dir, index := filepath.Join(tmp, "new"), filepath.Join(tmp, "new-index")
	if err := os.Mkdir(dir, 0o700); err != nil {
		return "", err
	}
	if _, err := f.copyGit(ctx, dir, index, nil, "read-tree", to); err != nil {
		return "", err
	}
	if _, err := f.copyGit(ctx, dir, index, paths(come), "checkout-index", "--force", "-z", "--stdin"); err != nil {
		return "", err
	}
	release, err := b.repo.HoldObjects(ctx)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, release()) }()
	ref := f.ref + "-checkout"
	s, err := snapshot.Open(ctx, dir, f.store, ref, nil)
	if err != nil {
		return "", err
	}
	if id, err = s.Snapshot(ctx); err != nil {
		return "", err
	}
	tree, err := b.repo.Over(ctx, b.raw, gone, id)
	if err != nil {
		return "", err
	}
	if id, err = f.git.commitTree(ctx, f.store, tree, "Theora: 바뀐 뒤의 폴더"); err != nil {
		return "", err
	}
	_, err = f.git.run(ctx, f.store, nil, "update-ref", ref, id)
	return id, err
}

// differ names the files of one tree that are not in the other as they are, and the other way round. A submodule is no file,
// and what lies in it is its own.
func (f localFolder) differ(ctx context.Context, from, to string) (gone, come []string, err error) {
	out, err := f.git.run(ctx, f.objects, nil, "diff-tree", "-r", "-z", "--no-renames", from, to)
	facts := strings.Split(string(out), "\x00")
	file := func(mode string) bool { return mode != "000000" && mode != "160000" }
	for i := 0; i+1 < len(facts); i += 2 {
		modes := strings.Fields(strings.TrimPrefix(facts[i], ":"))
		if file(modes[0]) {
			gone = append(gone, facts[i+1])
		}
		if file(modes[1]) {
			come = append(come, facts[i+1])
		}
	}
	return gone, come, err
}

// paths is a list for the --stdin and -z of Git.
func paths(names []string) []byte {
	var list []byte
	for _, name := range names {
		list = append(append(list, name...), 0)
	}
	return list
}

// known fails when the folder holds something else in one of the files than the tree that Git gave for it. Git does not look
// at a file that the person told it to take for unchanged, and what is in there would be lost.
func (f localFolder) known(ctx context.Context, tmp string, b folderBackup, tree string, names []string) error {
	if len(names) == 0 {
		return nil
	}
	dir, index := filepath.Join(tmp, "old"), filepath.Join(tmp, "old-index")
	if err := os.Mkdir(dir, 0o700); err != nil {
		return err
	}
	if err := b.repo.Take(ctx, b.raw, names, dir); err != nil {
		return err
	}
	if _, err := f.copyGit(ctx, dir, index, nil, "read-tree", tree); err != nil {
		return err
	}
	if _, err := f.copyGit(ctx, dir, index, paths(names), "update-index", "--add", "--remove", "--replace", "-z", "--stdin"); err != nil {
		return err
	}
	out, err := f.copyGit(ctx, dir, index, nil, "diff-index", "--cached", "--name-only", "--no-renames", "-z", tree)
	if err != nil || len(out) == 0 {
		return err
	}
	other := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	return lang.Errorf("Git은 바뀌지 않았다고 보는데 폴더에는 다른 내용이 있는 파일이 있어 쓰지 않았습니다: %s. git update-index의 --no-assume-unchanged와 --no-skip-worktree로 그 파일의 표시를 지운 뒤 다시 하세요", strings.Join(other[:min(len(other), 10)], ", "))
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
