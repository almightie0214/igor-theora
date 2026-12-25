package conversation

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/core/snapshot"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/core/taskloop"
)

// worksIn lists all that work in the folder of a worktree.
func (e *Engine) worksIn(w store.Worktree) ([]store.HeldWorktree, error) {
	all, err := e.Store.Worktrees()
	return slices.DeleteFunc(all, func(other store.HeldWorktree) bool {
		return other.State == store.WorktreeCleared || other.Made() != w.Made()
	}), err
}

// remains are what is left of a worktree whose folder is not there.
type remains struct {
	store.Worktree                      // of the conversation that has them
	id, dir        string               // of that conversation, and its folder
	kept           *snapshot.Turn       // nil for the files of a commit alone
	of             []store.HeldWorktree // all that had no more than this in the folder, the one that asks first
}

// remainsOf finds the last that is known of what a conversation had in its worktree. One that kept a copy and left the folder
// to others knows less than they do. When these are not here now, it goes on from its own copy, and they from theirs.
func (e *Engine) remainsOf(c store.Conversation) (r remains, err error) {
	all, err := e.Store.Worktrees()
	if err != nil {
		return r, err
	}
	all = slices.DeleteFunc(all, func(w store.HeldWorktree) bool { return w.ID == c.ID || w.State != c.Worktree.State })
	r = remains{Worktree: *c.Worktree, id: c.ID, dir: c.Dir}
	if r.kept, err = keptTurn(c.Dir); err != nil {
		return r, err
	}
	for _, w := range all {
		if w.State != store.WorktreeMade && r.lessThan(w, *c.Worktree) {
			dir := filepath.Join(filepath.Dir(c.Dir), w.ID)
			kept, err := keptTurn(dir)
			if err != nil {
				return r, err
			}
			if kept != nil {
				r = remains{Worktree: w.Worktree, id: w.ID, dir: dir, kept: kept}
			}
		}
	}
	r.of = []store.HeldWorktree{{Worktree: *c.Worktree, ID: c.ID}}
	for _, w := range all {
		if !r.Behind && slices.Contains(r.Line, w.Made()) {
			r.of = append(r.of, w)
		}
	}
	return r, nil
}

// lessThan tells whether another copy has all that a conversation had in its worktree, and more than these.
func (r remains) lessThan(other store.HeldWorktree, its store.Worktree) bool {
	return !other.Behind && slices.Contains(other.Line, its.Made()) && (r.kept == nil || r.Behind || len(other.Line) > len(r.Line))
}

// goOn is the line that a folder goes on which is made from these.
func (r remains) goOn() []string {
	if r.Behind {
		return nil
	}
	return r.Line
}

func (r remains) ids() (ids []string) {
	for _, w := range r.of {
		ids = append(ids, w.ID)
	}
	return ids
}

// late are those that were gone while others went on.
func (r remains) late() (ids []string) {
	for _, w := range r.of {
		if w.Behind && w.ID != r.id {
			ids = append(ids, w.ID)
		}
	}
	return ids
}

// dropCopies drops what was kept of a worktree once its folder has all of it.
func dropCopies(ctx context.Context, c store.Conversation, left remains) error {
	var errs []error
	for _, id := range left.ids() {
		errs = append(errs, dropBackup(ctx, filepath.Join(filepath.Dir(c.Dir), id), keepName))
	}
	return errors.Join(errs...)
}

// forgetCopy drops the copy of a conversation that goes on in a folder where others went on without it.
func (e *Engine) forgetCopy(ctx context.Context, c store.Conversation) error {
	kept, err := keptTurn(c.Dir)
	if err != nil || kept == nil {
		return err
	}
	in, err := e.worksIn(*c.Worktree)
	if err != nil {
		return err
	}
	for _, w := range in {
		if other, err := keptTurn(filepath.Join(filepath.Dir(c.Dir), w.ID)); err == nil && other == nil {
			e.shareAlike(ctx, w.ID, []string{c.ID})
			break
		}
	}
	return dropBackup(ctx, c.Dir, keepName)
}

// shareAlike has conversations that were gone for a while know from another when the files of their worktree and of the
// project were last alike. Without that a pull only finds more that overlaps.
func (e *Engine) shareAlike(ctx context.Context, from string, late []string) {
	c, err := e.Store.Conversation(from)
	if err == nil {
		var p taskloop.Pull
		if p, err = e.pullOf(c); err == nil {
			p.Beside = nil
			for _, id := range late {
				p.Beside = append(p.Beside, filepath.Join(filepath.Dir(c.Dir), id))
			}
			err = p.Share(ctx)
		}
	}
	if err != nil {
		e.Report(lang.Textf("작업 사본과 프로젝트 폴더가 언제 같았는지 옮겨 적지 못함 (%s)", strings.Join(late, ", ")), err)
	}
}

// stays is why a worktree cannot be cleared: nothing would have any more what is in there.
type stays struct{ error }

func (e stays) Unwrap() error { return e.error }

// Stays tells whether a worktree was not cleared because of what is in there.
func Stays(err error) bool {
	_, is := errors.AsType[stays](err)
	return is
}

// repairLink writes the .git file of a worktree again when something in there removed it.
func repairLink(ctx context.Context, c store.Conversation) error {
	_, err := os.Lstat(filepath.Join(c.Worktree.Folder, ".git"))
	if errors.Is(err, os.ErrNotExist) { // Told of the folder, Git fails although it repairs it.
		_, err = projectGit(ctx, c.Project, nil, "worktree", "repair")
	}
	return err
}

// gitOf finds the Git folder of a worktree. Models can write the file that tells of it, so it has to be one that the
// repository of the project knows.
func gitOf(ctx context.Context, project, folder string) (string, error) {
	link, err := permission.ReadLink(folder)
	if err != nil {
		return "", err
	}
	out, err := readProjectGit(ctx, project, nil, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", err
	}
	its, err := os.Stat(strings.TrimSuffix(string(out), "\n"))
	if err != nil {
		return "", err
	}
	if shared, err := os.Stat(link.Shared); err != nil || !os.SameFile(its, shared) {
		return "", stays{lang.Errorf("작업 사본의 .git이 프로젝트의 저장소를 가리키지 않아 치울 수 없습니다. 그 안에 따로 만든 저장소면 필요한 것을 옮긴 뒤 그 .git을 지우고 다시 하세요: %s", filepath.Join(folder, ".git"))}
	}
	return link.Own, nil
}

// takes tells what a copy of a worktree takes, and its Git folder, or why it has to stay.
func (e *Engine) takes(ctx context.Context, project, folder string) (s snapshot.Scope, git string, err error) {
	if git, err = gitOf(ctx, project, folder); err != nil {
		return s, "", err
	}
	on, err := merging(git)
	if err != nil {
		return s, "", err
	}
	if on {
		return s, "", stays{lang.Errorf("합치는 중이라 작업 사본을 치울 수 없습니다")}
	}
	if s, err = e.scopeOf(ctx, folder); err != nil {
		return s, "", err
	}
	only, err := onlyThere(ctx, git, folder, s)
	if err != nil {
		return s, "", err
	}
	if len(only) > 0 {
		return s, "", stays{lang.Errorf("작업 사본 안의 다른 Git 저장소에만 있는 커밋이나 파일이 있어 치울 수 없습니다. 그 저장소에서 커밋해 push하거나, 폴더를 옮기거나 지운 뒤 다시 하세요: %s", strings.Join(only, ", "))}
	}
	return s, git, nil
}

// onlyThere names the other repositories in a worktree that have commits or files which nothing else has: they go with its
// folder or its Git folder, and no copy takes them. The files of a submodule are the project's, and are taken.
func onlyThere(ctx context.Context, git, folder string, scope snapshot.Scope) (names []string, err error) {
	repositories, err := permission.Modules(git)
	if err != nil {
		return nil, err
	}
	for _, name := range scope.Modules {
		git := filepath.Join(folder, filepath.FromSlash(name), ".git")
		if info, err := os.Lstat(git); err == nil && info.IsDir() {
			repositories = append(repositories, git)
		}
	}
	for _, git := range repositories {
		if !pushed(ctx, git) {
			names = append(names, git)
		}
	}
	for _, name := range scope.Excludes {
		if dir := filepath.Join(folder, filepath.FromSlash(name)); !elsewhere(ctx, dir) {
			names = append(names, dir)
		}
	}
	return names, ctx.Err()
}

// elsewhere tells that all of the repository in a folder is somewhere else too, but for the folders that it ignores. Of one
// that Git does not read nobody knows.
func elsewhere(ctx context.Context, dir string) bool {
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() { // A link is removed, and not what it leads to.
		return true
	}
	git := filepath.Join(dir, ".git")
	read := func(args ...string) (string, error) { return readGitFolder(ctx, git, dir, args...) }
	switch info, err := os.Lstat(git); {
	case errors.Is(err, os.ErrNotExist):
		return true
	case err != nil:
		return false
	case info.IsDir():
		if inner, err := permission.Modules(git); err != nil || slices.ContainsFunc(append(inner, git), func(git string) bool { return !pushed(ctx, git) }) {
			return false
		}
	default: // Its commits are where this leads. Git goes no other way when that is nowhere.
		read = func(args ...string) (string, error) {
			out, err := readProjectGit(ctx, dir, nil, args...)
			return string(out), err
		}
	}
	status, err := read("status", "--porcelain", "-z", "--no-renames", "--ignored", "--ignore-submodules=dirty")
	if err != nil || slices.ContainsFunc(strings.Split(status, "\x00"), func(line string) bool {
		return line != "" && !(strings.HasPrefix(line, "!! ") && strings.HasSuffix(line, "/"))
	}) {
		return false
	}
	index, err := read("ls-files", "--stage", "-z")
	return err == nil && !slices.ContainsFunc(strings.Split(index, "\x00"), func(line string) bool {
		facts, name, _ := strings.Cut(line, "\t")
		return strings.HasPrefix(facts, "160000 ") && !elsewhere(ctx, filepath.Join(dir, filepath.FromSlash(name)))
	})
}

// pushed tells that a remote has all commits of a repository, as far as is known here. A tag may have come from one without
// its commits being on a branch there.
func pushed(ctx context.Context, git string) bool {
	count, err := readGitFolder(ctx, git, git, "rev-list", "--count", "--exclude=refs/tags/*", "--all", "--not", "--remotes")
	return err == nil && strings.TrimSpace(count) == "0"
}

func readGitFolder(ctx context.Context, git, work string, args ...string) (string, error) {
	cmd, err := gitops.FolderCommand(ctx, git, work, append([]string{"-c", "core.fsmonitor=false", "--no-optional-locks"}, args...)...)
	if err != nil {
		return "", err
	}
	out, err := cmd.Output()
	return string(out), err
}
