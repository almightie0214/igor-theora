package taskloop

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/snapshot"
)

// Pull brings what the worktree of a conversation holds into the folder of its project: commits as commits, and the rest
// not committed. What only the project's folder holds stays.
type Pull struct {
	From, Into string   // the worktree and the project's folder, as the disk spells them
	Dir        string   // the folder of the conversation
	Beside     []string // the folders of the others that work in the same worktree
	Lock       string   // the file that has the changes of the project's folder take turns
}

// sameRef names the files that both folders held when they were last alike. Git finds them by itself as what both sides
// began with, for the files of either side are made a commit that follows them.
const sameRef = "refs/turns/same"

func (p Pull) store() string   { return filepath.Join(p.Dir, "turns.git") }
func (p Pull) scratch() string { return filepath.Join(p.Dir, "pull") }

// PullPlan is what a pull would do now.
type PullPlan struct {
	From  PullSide   `json:"from"`
	Into  PullSide   `json:"into"`
	Files []PullFile `json:"files"` // that change in the project's folder
	// Joins says that a commit is made for the commits of both.
	Joins bool `json:"joins,omitzero"`
	// Sum names the state of both folders. It is another one as soon as either changes.
	Sum string `json:"sum"`
}

// PullSide is one of the two folders.
type PullSide struct {
	Branch   string `json:"branch"` // the start of the commit's id when Detached: it is on none
	Detached bool   `json:"detached,omitzero"`
	Commits  int    `json:"commits"` // that the other lacks
	Files    int    `json:"files"`   // that are not committed
}

// PullFile is a file that a pull changes in the project's folder.
type PullFile struct {
	Path    string `json:"path"`
	Added   *int   `json:"added"` // nil for no text
	Deleted *int   `json:"deleted"`
	Both    bool   `json:"both,omitzero"`    // the project's folder changed it too
	Overlap bool   `json:"overlap,omitzero"` // in the same lines
	Mine    bool   `json:"mine,omitzero"`    // and that change is not committed
}

// Overlaps lists the files that both sides changed in the same lines.
func (p PullPlan) Overlaps() (paths []string) {
	for _, f := range p.Files {
		if f.Overlap {
			paths = append(paths, f.Path)
		}
	}
	return paths
}

// Nothing says that the project's folder has it all.
func (p PullPlan) Nothing() bool { return len(p.Files) == 0 && p.From.Commits == 0 }

// Plan reads both folders and tries the merge. It changes neither.
func (p Pull) Plan(ctx context.Context) (plan PullPlan, err error) {
	err = p.aside(ctx, func(x *pulling) error {
		plan, _, err = x.plan(ctx)
		return err
	})
	return plan, err
}

// aside reads in a folder of its own, for several may ask at once.
func (p Pull) aside(ctx context.Context, read func(*pulling) error) (err error) {
	if err := os.MkdirAll(p.scratch(), 0o700); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(p.scratch(), "look-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, fileio.RemoveAll(dir), removeEmpty(p.scratch())) }()
	x, err := p.open(ctx, dir)
	if err != nil {
		return err
	}
	return read(x)
}

func removeEmpty(dir string) error {
	if err := os.Remove(dir); err != nil && !errors.Is(err, os.ErrExist) && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// pulling is a pull with what it works with.
type pulling struct {
	Pull
	git        localGit
	dir        string // for all that is made on the way
	repo       string // a repository of Theora's that borrows the objects of the project's and of the conversation's
	format     string
	same       string // the commit of sameRef, empty for none
	from, into checkedOut
}

// checkedOut is what a folder holds: its commit and branch, and the trees of what is staged and of its files. Those that Git
// ignores do not count.
type checkedOut struct{ commit, branch, index, files string }

func (p Pull) open(ctx context.Context, dir string) (*pulling, error) {
	x := &pulling{Pull: p, dir: dir, repo: filepath.Join(dir, "export")}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	out, err := userGit(ctx, p.Into, nil, nil, "rev-parse", "--path-format=absolute", "--show-object-format", "--git-common-dir")
	if err != nil {
		return nil, err
	}
	format, common, _ := strings.Cut(strings.TrimSuffix(string(out), "\n"), "\n")
	x.format = format
	if x.git, err = isolatedGit(dir); err != nil {
		return nil, err
	}
	if err := os.WriteFile(x.git.empty, nil, 0o600); err != nil {
		return nil, err
	}
	if _, err := x.git.run(ctx, dir, nil, "init", "--quiet", "--template=", "--object-format="+format, "--", x.repo); err != nil {
		return nil, err
	}
	heads := snapshot.HeadStore(p.store(), format)
	lent := gitops.Alternate(filepath.Join(common, "objects")) + "\n" + gitops.Alternate(filepath.Join(heads, "objects")) + "\n"
	if err := os.WriteFile(filepath.Join(x.repo, ".git", "objects", "info", "alternates"), []byte(lent), 0o600); err != nil {
		return nil, err
	}
	// A project may hold only the end of its history.
	if data, err := os.ReadFile(filepath.Join(common, "shallow")); err == nil {
		if err := os.WriteFile(filepath.Join(x.repo, ".git", "shallow"), data, 0o600); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if x.into.commit, x.into.branch, err = checkoutHead(ctx, p.Into); err != nil {
		return nil, err
	}
	x.git.env = append(x.git.env, "GIT_ATTR_SOURCE="+gitops.EmptyTree(x.into.commit))
	x.same, err = lastAlike(ctx, x.git, heads)
	return x, err
}

// lastAlike finds the commit of sameRef in a store, empty for none.
func lastAlike(ctx context.Context, git localGit, heads string) (string, error) {
	if _, err := os.Stat(filepath.Join(heads, "HEAD")); errors.Is(err, os.ErrNotExist) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	return git.value(ctx, heads, "for-each-ref", "--format=%(objectname)", sameRef)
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

// read finds out what a folder holds. It writes nothing there, for the user's Git gets an index and a store of its own.
func (x *pulling) read(ctx context.Context, dir string) (c checkedOut, err error) {
	if c.commit, c.branch, err = checkoutHead(ctx, dir); err != nil {
		return c, err
	}
	c.index, c.files, err = localFolder{dir: dir, objects: x.repo, scratch: x.dir}.read(ctx)
	return c, err
}

// with gives a tree in which the named files are as another has them.
func (x *pulling) with(ctx context.Context, tree, other string, names []string) (string, error) {
	g := x.git
	g.env = append(slices.Clone(g.env), "GIT_INDEX_FILE="+filepath.Join(x.dir, "with-index"))
	if _, err := g.run(ctx, x.repo, nil, "read-tree", tree); err != nil {
		return "", err
	}
	out, err := g.run(ctx, x.repo, nil, "ls-tree", "-r", "-z", "--full-tree", other)
	if err != nil {
		return "", err
	}
	there := map[string]string{}
	for row := range strings.SplitSeq(string(out), "\x00") {
		if fact, name, ok := strings.Cut(row, "\t"); ok {
			there[name] = fact
		}
	}
	var lines strings.Builder
	for _, gone := range []bool{true, false} { // A folder may stand where a file was.
		for _, name := range names {
			fact, ok := there[name]
			if ok == gone {
				continue
			}
			if !ok {
				fact = "0 " + strings.Repeat("0", len(tree))
			}
			lines.WriteString(fact + "\t" + name + "\x00")
		}
	}
	if _, err := g.run(ctx, x.repo, []byte(lines.String()), "update-index", "-z", "--index-info"); err != nil {
		return "", err
	}
	return g.value(ctx, x.repo, "write-tree")
}

// joined is what both sides make together.
type joined struct {
	files   string // a tree, with marks in what overlaps
	overlap []string
	commit  string // the one that the project's folder is to be on, empty when it has to be made
	tree    string // of the one to be made
	from    string // the commit of the worktree's files, which the project's folder holds after the pull
}

// join merges the files of the worktree with those of a tree, which the project's folder holds, and the commits of both.
func (x *pulling) join(ctx context.Context, into string) (j joined, err error) {
	merge := func(since ...string) (string, []string, error) {
		left, err := x.git.commitTree(ctx, x.repo, into, "Theora: 프로젝트 폴더의 파일", append([]string{x.into.commit}, since...)...)
		if err != nil {
			return "", nil, err
		}
		if j.from, err = x.git.commitTree(ctx, x.repo, x.from.files, "Theora: 작업 사본의 파일", append([]string{x.from.commit}, since...)...); err != nil {
			return "", nil, err
		}
		return x.git.mergeTree(ctx, x.repo, "", left, j.from)
	}
	if x.same == "" {
		j.files, j.overlap, err = merge()
	} else if j.files, j.overlap, err = x.joinSame(ctx, merge); err != nil {
		return j, err
	}
	if err != nil {
		return j, err
	}
	behind, ahead, err := x.apart(ctx)
	switch {
	case err != nil:
		return j, err
	case ahead == 0:
		j.commit = x.into.commit
	case behind == 0:
		j.commit = x.from.commit
	default:
		var overlap []string
		if j.tree, overlap, err = x.git.mergeTree(ctx, x.repo, "", x.into.commit, x.from.commit); err != nil {
			return j, err
		}
		j.overlap = append(j.overlap, overlap...)
	}
	slices.Sort(j.overlap)
	j.overlap = slices.Compact(j.overlap)
	return j, nil
}

// joinSame merges by when both were last alike. A file that then overlaps may not do so by the commits alone: its lines went
// into the project's folder before and the person took them out again, or the worktree has merged what came of them.
func (x *pulling) joinSame(ctx context.Context, merge func(since ...string) (string, []string, error)) (string, []string, error) {
	files, overlap, err := merge(x.same)
	if err != nil || len(overlap) == 0 {
		return files, overlap, err
	}
	other, left, err := merge()
	if err != nil {
		return "", nil, err
	}
	free := slices.DeleteFunc(slices.Clone(overlap), func(name string) bool { return slices.Contains(left, name) })
	if len(free) > 0 {
		if files, err = x.with(ctx, files, other, free); err != nil {
			return "", nil, err
		}
		overlap = slices.DeleteFunc(overlap, func(name string) bool { return slices.Contains(free, name) })
	}
	_, _, err = merge(x.same) // What is kept of this pull follows the one before.
	return files, overlap, err
}

// apart counts the commits that only one of the folders has.
func (x *pulling) apart(ctx context.Context) (into, from int, err error) {
	out, err := x.git.value(ctx, x.repo, "rev-list", "--left-right", "--count", x.into.commit+"..."+x.from.commit)
	if err != nil {
		return 0, 0, err
	}
	left, right, _ := strings.Cut(out, "\t")
	into, err = strconv.Atoi(left)
	from, other := strconv.Atoi(right)
	return into, from, errors.Join(err, other)
}

func (x *pulling) plan(ctx context.Context) (plan PullPlan, j joined, err error) {
	if x.into, err = x.read(ctx, x.Into); err != nil {
		return plan, j, err
	}
	if x.from, err = x.read(ctx, x.From); err != nil {
		return plan, j, err
	}
	sum := sha256.Sum256([]byte(strings.Join([]string{x.into.commit, x.into.branch, x.into.index, x.into.files, x.from.commit, x.from.files, x.same}, "\n")))
	plan.Sum = hex.EncodeToString(sum[:])
	if j, err = x.join(ctx, x.into.files); err != nil {
		return plan, j, err
	}
	plan.Joins = j.commit == ""
	plan.Into, plan.From = side(x.into), side(x.from)
	if plan.Into.Commits, plan.From.Commits, err = x.apart(ctx); err != nil {
		return plan, j, err
	}
	mine, err := x.names(ctx, x.into.commit, x.into.files)
	if err != nil {
		return plan, j, err
	}
	loose, err := x.names(ctx, x.from.commit, x.from.files)
	if err != nil {
		return plan, j, err
	}
	plan.Into.Files, plan.From.Files = len(mine), len(loose)
	kept, err := x.names(ctx, x.from.files, j.files) // What is not as in the worktree has something of the project's folder.
	if err != nil {
		return plan, j, err
	}
	plan.Files, err = x.files(ctx, j, mine, kept)
	return plan, j, err
}

func side(c checkedOut) PullSide {
	if name, ok := strings.CutPrefix(c.branch, "refs/heads/"); ok {
		return PullSide{Branch: name}
	}
	return PullSide{Branch: c.commit[:12], Detached: true}
}

func (x *pulling) names(ctx context.Context, from, to string) (map[string]bool, error) {
	out, err := x.git.run(ctx, x.repo, nil, "diff-tree", "-r", "-z", "--no-renames", "--name-only", from, to)
	names := map[string]bool{}
	for name := range strings.SplitSeq(string(out), "\x00") {
		if name != "" {
			names[name] = true
		}
	}
	return names, err
}

// files counts what changes in the project's folder. Of what overlaps it counts what the worktree has instead.
func (x *pulling) files(ctx context.Context, j joined, mine, kept map[string]bool) ([]PullFile, error) {
	files := []PullFile{}
	count := func(to string, overlap bool) error {
		out, err := x.git.run(ctx, x.repo, nil, "diff-tree", "-r", "-z", "--no-renames", "--no-ext-diff", "--no-textconv", "--numstat", x.into.files, to)
		for row := range strings.SplitSeq(string(out), "\x00") {
			part := strings.SplitN(row, "\t", 3)
			if len(part) < 3 || slices.Contains(j.overlap, part[2]) != overlap {
				continue
			}
			f := PullFile{Path: part[2], Both: kept[part[2]], Overlap: overlap, Mine: overlap && mine[part[2]]}
			added, no := strconv.Atoi(part[0])
			if deleted, err := strconv.Atoi(part[1]); err == nil && no == nil {
				f.Added, f.Deleted = &added, &deleted
			}
			files = append(files, f)
		}
		return err
	}
	if err := count(j.files, false); err != nil {
		return nil, err
	}
	if err := count(x.from.files, true); err != nil {
		return nil, err
	}
	for _, name := range j.overlap { // Commits may overlap where the files are the same.
		if !slices.ContainsFunc(files, func(f PullFile) bool { return f.Path == name }) {
			files = append(files, PullFile{Path: name, Overlap: true, Mine: mine[name]})
		}
	}
	slices.SortFunc(files, func(a, b PullFile) int { return strings.Compare(a.Path, b.Path) })
	return files, nil
}

// Begin keeps the files of a worktree as those that the project's folder holds too.
func (p Pull) Begin(ctx context.Context) error {
	return p.aside(ctx, func(x *pulling) (err error) {
		if x.same != "" {
			return nil // The conversation that it forked off knew better.
		}
		if x.from, err = x.read(ctx, p.From); err != nil {
			return err
		}
		commit, err := x.git.commitTree(ctx, x.repo, x.from.files, "Theora: 작업 사본의 파일", x.from.commit)
		if err != nil {
			return err
		}
		return x.alike(ctx, commit)
	})
}

// Inherit tells a fork, whose folder is to, when its files were last alike with those of the project: it has them from an
// answer that was given at a time, on a commit that both have. When they were pulled since, that is what it begins with.
func (p Pull) Inherit(ctx context.Context, to, base string, at time.Time) error {
	last, err := p.Last()
	if err != nil || last != nil && last.At.After(at) {
		return err
	}
	return p.aside(ctx, func(x *pulling) error {
		commit := cmp.Or(x.same, base)
		return x.keep(ctx, to, commit, sameRef)
	})
}

// Share has those beside the conversation know what it knows of when the files of both folders were last alike.
func (p Pull) Share(ctx context.Context) error {
	return p.aside(ctx, func(x *pulling) error { return x.alike(ctx, x.same) })
}

// alike has the conversation, and those beside it, know the commit of the files that both folders hold, empty for none.
func (x *pulling) alike(ctx context.Context, commit string) error {
	for _, dir := range append([]string{x.Dir}, x.Beside...) {
		if commit != "" {
			if err := x.keep(ctx, dir, commit, sameRef); err != nil {
				return err
			}
			continue
		}
		heads := snapshot.HeadStore(Pull{Dir: dir}.store(), x.format)
		if last, err := lastAlike(ctx, x.git, heads); err != nil {
			return err
		} else if last != "" {
			if _, err := x.git.run(ctx, heads, nil, "update-ref", "-d", sameRef); err != nil {
				return err
			}
		}
	}
	return nil
}

// keep has a conversation keep a commit under a ref.
func (x *pulling) keep(ctx context.Context, dir, commit, ref string) error {
	r, err := snapshot.Open(ctx, x.Into, Pull{Dir: dir}.store(), sameRef, nil)
	if err != nil {
		return err
	}
	return r.KeepCommit(ctx, x.repo, commit, ref, x.format)
}
