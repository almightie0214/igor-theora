package permission

import (
	"errors"
	"io/fs"
	"os"
	pathpkg "path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

// gitKind names what Git reads from one kind of Git folder: the entries that hold
// its configuration, name the programs it runs, or send it to other folders, and
// those of them a folder of this kind may lack.
type gitKind struct{ read, fill []string }

var (
	// A repository's Git folder: the project's .git or a submodule's under modules.
	// commondir sends Git to another folder for all the rest; alternates lets
	// commits leave out objects another folder holds.
	repositoryFolder = gitKind{
		read: []string{"config", "config.worktree", "commondir", "hooks/**", "objects/info/alternates"},
		fill: []string{"config", "config.worktree", "commondir", "hooks/**", "objects/info/alternates"},
	}
	// A linked checkout's Git folder under worktrees. Git reads configuration and
	// hooks from the common folder; commondir and gitdir are always there, and
	// git worktree prune deletes the folder when gitdir names no checkout.
	linkedFolder = gitKind{read: []string{"config.worktree", "commondir", "gitdir"}, fill: []string{"config.worktree"}}
	// The repository's folder as the sandbox of a linked checkout sees it, which writes only in the folders of
	// sharedFolders there.
	sharedFolder = gitKind{read: []string{"objects/info/alternates"}, fill: []string{"objects/info/alternates"}}
)

// sharedFolders are what Git writes for a commit in a linked checkout, out of what the checkouts of a repository share.
// Git works there without the rest: it deletes no branch or tag, packs nothing and changes no settings.
var sharedFolders = []string{"objects", "refs", "logs", "reftable", "lfs", "rr-cache"}

// gitEntries are every locked Git entry, as the locked rules name them.
var gitEntries = []string{"config", "config.worktree", "commondir", "gitdir", "hooks/**", "objects/info/alternates"}

// placeholderText is what Git reads as if the entry were absent. A commondir
// naming its own folder changes nothing but how rev-parse prints it; Git cannot
// read an empty one. Other placeholders are empty files, or an empty hooks folder.
var placeholderText = map[string]string{"commondir": "."}

// SandboxPaths gives the sandbox the same protection as the locked rules, as
// literal paths: every locked read denial, and in each of the folders the locked
// entries of its Git folders that exist. A folder lock (/**) denies the folder.
// Missing read denials are left out, since a sandbox protects what it can find;
// call MakePlaceholders first so that the Git entries exist.
func (r *Rules) SandboxPaths(folders ...string) (denyRead, denyWrite []string, err error) {
	seen := map[string]bool{}
	add := func(list *[]string, name string) {
		if _, err := os.Lstat(name); !errors.Is(err, fs.ErrNotExist) && !seen[folded(name)] {
			seen[folded(name)] = true
			*list = append(*list, name)
		}
	}
	for _, path := range r.LockedReadPaths() {
		add(&denyRead, path)
	}
	// Every locked read denial also has a locked write denial.
	for _, path := range denyRead {
		if slices.ContainsFunc(folders, func(folder string) bool { return within(folder, path) }) {
			denyWrite = append(denyWrite, path)
		}
	}
	for _, folder := range folders {
		names, err := GitNames(folder)
		if err != nil {
			return nil, nil, err
		}
		for _, name := range names {
			add(&denyWrite, name)
		}
	}
	return denyRead, denyWrite, nil
}

// GitNames lists the locked entries of the Git folders of a checkout, also those it lacks.
func GitNames(folder string) (names []string, err error) {
	err = gitFolders(folder, func(dir string, kind gitKind) error {
		for _, entry := range kind.read {
			names = append(names, filepath.Join(dir, filepath.FromSlash(strings.TrimSuffix(entry, "/**"))))
		}
		return nil
	})
	if dot := filepath.Join(folder, ".git"); !slices.Contains(names, filepath.Join(dot, "config")) {
		names = append(names, dot) // A link file, or none yet.
	}
	return names, err
}

// Link is where the .git file of a linked checkout leads.
type Link struct {
	Own    string // its own Git folder
	Shared string // the folder of the repository, which its checkouts share
}

// ReadLink reads the .git file of a checkout, if it has one. Shared is empty unless that repository knows the checkout, so
// that a .git file which a model wrote opens no other repository to it.
func ReadLink(folder string) (link Link, err error) {
	dot := filepath.Join(folder, ".git")
	if info, err := os.Lstat(dot); errors.Is(err, fs.ErrNotExist) || err == nil && !info.Mode().IsRegular() {
		return link, nil
	} else if err != nil {
		return link, err
	}
	if link.Own, err = namedIn(folder, dot); err != nil || link.Own == "" {
		return link, err
	}
	shared, err := namedIn(link.Own, filepath.Join(link.Own, "commondir"))
	if errors.Is(err, fs.ErrNotExist) || err == nil && shared == "" {
		return link, nil // A submodule, or its folder is gone.
	} else if err != nil {
		return link, err
	}
	back, err := namedIn(link.Own, filepath.Join(link.Own, "gitdir"))
	if err == nil && sameFile(back, dot) && sameFile(filepath.Dir(link.Own), filepath.Join(shared, "worktrees")) {
		link.Shared = shared
	}
	return link, nil
}

// namedIn gives the path that a file of Git's names, which may be relative to a folder. Of one on another computer it gives
// none: a model may have written it, and asking there tells that computer who the person is.
func namedIn(folder, file string) (string, error) {
	text, err := os.ReadFile(file)
	if err != nil {
		return "", err
	}
	path := filepath.FromSlash(strings.TrimPrefix(strings.TrimRight(string(text), "\r\n"), "gitdir: "))
	if fileio.Remote(folder, path) {
		return "", nil
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(folder, path)
	}
	return filepath.Clean(path), nil
}

func sameFile(a, b string) bool {
	one, err := os.Stat(a)
	if err != nil {
		return false
	}
	other, err := os.Stat(b)
	return err == nil && os.SameFile(one, other)
}

// GitWrites lists the folders outside a linked checkout that Git must write for a commit in it. One that a link stands for
// is left out, since it may lead anywhere.
func GitWrites(folder string) (folders []string, err error) {
	link, err := ReadLink(folder)
	if err != nil || link.Shared == "" {
		return nil, err
	}
	if link.Shared, err = physical(link.Shared); err != nil {
		return nil, err
	}
	if link.Own, err = physical(link.Own); err != nil {
		return nil, err
	}
	for _, name := range sharedFolders {
		path := filepath.Join(link.Shared, name)
		if info, err := os.Lstat(path); err != nil || !info.IsDir() {
			continue
		}
		if real, err := physical(path); err == nil && folded(real) == folded(path) {
			folders = append(folders, path)
		}
	}
	return append(folders, link.Own), nil
}

// GitPlaceholders lists the locked Git entries missing from the Git folders under
// a folder. A sandbox can only protect a name that exists, and Git creates its own
// files in its folders, so the caller records these, makes them with
// MakePlaceholders, and removes them with RemovePlaceholders once no sandbox needs
// them.
func GitPlaceholders(folder string) (missing []string, err error) {
	err = gitFolders(folder, func(dir string, kind gitKind) error {
		for _, entry := range kind.fill {
			path := filepath.Join(dir, filepath.FromSlash(strings.TrimSuffix(entry, "/**")))
			_, err := os.Lstat(path)
			if !errors.Is(err, fs.ErrNotExist) {
				continue
			}
			// ponytail: Git makes objects/info at init and clone; without it alternates stays open.
			if _, err := os.Lstat(filepath.Dir(path)); err == nil {
				missing = append(missing, path)
			}
		}
		return nil
	})
	return missing, err
}

// gitFolders visits a repository's Git folder and the Git folders Git reads inside
// it: linked checkouts' folders under worktrees, and submodules' folders under modules with their own. For a linked checkout
// that is its own folder and the repository's. In a folder without Git there is none. It never looks inside refs, logs or objects, whose
// folders can hold a HEAD or an objects folder of their own (a branch objects/x).
func gitFolders(repo string, visit func(dir string, kind gitKind) error) error {
	root := filepath.Join(repo, ".git")
	if info, err := os.Lstat(root); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	} else if !info.IsDir() {
		link, err := ReadLink(repo)
		if err != nil || link.Shared == "" {
			return err
		}
		return errors.Join(visit(link.Own, linkedFolder), visit(link.Shared, sharedFolder))
	}
	var repository func(dir string) error
	repository = func(dir string) error {
		if err := visit(dir, repositoryFolder); err != nil {
			return err
		}
		linked, err := os.ReadDir(filepath.Join(dir, "worktrees"))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		for _, entry := range linked {
			if entry.IsDir() {
				if err := visit(filepath.Join(dir, "worktrees", entry.Name()), linkedFolder); err != nil {
					return err
				}
			}
		}
		return modules(filepath.Join(dir, "modules"), repository)
	}
	return repository(root)
}

// modules visits the Git folders of submodules. The name of one can hold slashes, so its folder can sit deeper.
func modules(dir string, visit func(dir string) error) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	for _, entry := range entries {
		if err != nil || !entry.IsDir() {
			continue
		}
		sub := filepath.Join(dir, entry.Name())
		if isRepository(sub) {
			err = visit(sub)
		} else {
			err = modules(sub, visit)
		}
	}
	return err
}

// Modules lists the Git folders of submodules, and of theirs, that lie in a Git folder and go with it.
func Modules(dir string) (folders []string, err error) {
	var visit func(dir string) error
	visit = func(dir string) error {
		folders = append(folders, dir)
		return modules(filepath.Join(dir, "modules"), visit)
	}
	err = modules(filepath.Join(dir, "modules"), visit)
	return folders, err
}

func isRepository(dir string) bool {
	head, err := os.Lstat(filepath.Join(dir, "HEAD"))
	if err != nil || !head.Mode().IsRegular() {
		return false
	}
	objects, err := os.Lstat(filepath.Join(dir, "objects"))
	return err == nil && objects.IsDir()
}

// MakePlaceholders makes the entries GitPlaceholders listed. One that appeared
// since, such as another sandbox's placeholder, is left as it is.
func MakePlaceholders(paths []string) error {
	for _, path := range paths {
		var err error
		if filepath.Base(path) == "hooks" {
			err = os.Mkdir(path, 0o755)
		} else {
			err = createFile(path, placeholderText[filepath.Base(path)])
		}
		if err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
	}
	return nil
}

func createFile(path, text string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	return errors.Join(err, f.Close())
}

// RemovePlaceholders removes the placeholders MakePlaceholders made. One the person has
// since filled stays, as theirs.
func RemovePlaceholders(paths []string) error {
	var errs []error
	for _, path := range paths {
		if err := removePlaceholder(path); err != nil {
			errs = append(errs, lang.Errorf("Git 자리표시 %s: %w", path, err))
		}
	}
	return errors.Join(errs...)
}

func removePlaceholder(path string) error {
	base := filepath.Base(path)
	if !slices.ContainsFunc(gitEntries, func(e string) bool { return pathpkg.Base(strings.TrimSuffix(e, "/**")) == base }) {
		return lang.Errorf("Git 자리표시가 아님")
	}
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.IsDir() {
		entries, err := os.ReadDir(path)
		if err != nil || len(entries) > 0 {
			return err
		}
	} else if data, err := os.ReadFile(path); err != nil || !info.Mode().IsRegular() || string(data) != placeholderText[base] {
		return err
	}
	return os.Remove(path)
}

// LockedReadPaths includes future secrets as well as their existing physical aliases.
func (r *Rules) LockedReadPaths() []string {
	var paths []string
	for _, rule := range r.entries {
		if rule.Locked && rule.Action == "read" && rule.Effect == "deny" {
			paths = append(paths, folder(Absolute("", r.profile, rule.Target)))
			if alias := r.lockPaths[rule.Target]; alias != "" {
				paths = append(paths, folder(alias))
			}
		}
	}
	return paths
}

func folder(name string) string {
	return strings.TrimSuffix(filepath.Clean(name), string(filepath.Separator)+"**")
}
