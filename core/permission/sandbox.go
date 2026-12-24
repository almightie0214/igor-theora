package permission

import (
	"errors"
	"io/fs"
	"os"
	pathpkg "path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/gitops"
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
)

// gitEntries are every locked Git entry, as the locked rules name them.
var gitEntries = []string{"config", "config.worktree", "commondir", "gitdir", "hooks/**", "objects/info/alternates"}

// placeholderText is what Git reads as if the entry were absent. A commondir
// naming its own folder changes nothing but how rev-parse prints it; Git cannot
// read an empty one. Other placeholders are empty files, or an empty hooks or .git folder.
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
	if len(names) == 0 {
		// A link file, whose folder is outside the sandbox's writes, or the placeholder of a folder that is no repository.
		names = []string{filepath.Join(folder, ".git")}
	}
	return names, err
}

// GitPlaceholders lists the locked Git entries missing from the Git folders under
// a folder, or its .git when it is no repository: a sandbox that could make one
// there would choose the programs that Git runs for the person. A sandbox can only
// protect a name that exists, and Git creates its own files in its folders, so the
// caller records these, makes them with MakePlaceholders, and removes them with
// RemovePlaceholders once no sandbox needs them.
func GitPlaceholders(folder string) (missing []string, err error) {
	if _, err := os.Lstat(filepath.Join(folder, ".git")); errors.Is(err, fs.ErrNotExist) {
		return []string{filepath.Join(folder, ".git")}, nil
	}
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
// it, and none in a folder with a .git link or without Git: linked checkouts' folders under worktrees, and submodules' folders under
// modules with their own. It never looks inside refs, logs or objects, whose
// folders can hold a HEAD or an objects folder of their own (a branch objects/x).
func gitFolders(repo string, visit func(dir string, kind gitKind) error) error {
	root := filepath.Join(repo, ".git")
	if has, err := gitops.HasGit(repo); err != nil || !has {
		return err
	}
	if info, err := os.Lstat(root); err != nil || !info.IsDir() {
		return err
	}
	var repository, modules func(dir string) error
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
		return modules(filepath.Join(dir, "modules"))
	}
	// A submodule's name can hold slashes, so its folder can sit deeper under modules.
	modules = func(dir string) error {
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
				err = repository(sub)
			} else {
				err = modules(sub)
			}
		}
		return err
	}
	return repository(root)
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
		if name := filepath.Base(path); name == "hooks" || name == ".git" {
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
	if base != ".git" && !slices.ContainsFunc(gitEntries, func(e string) bool { return pathpkg.Base(strings.TrimSuffix(e, "/**")) == base }) {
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
