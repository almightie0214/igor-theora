package conversation

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

// TreeEntry is one row of a project folder.
type TreeEntry struct {
	Name    string `json:"name"`
	Dir     bool   `json:"dir,omitzero"`
	Ignored bool   `json:"ignored,omitzero"` // Git leaves it out
}

// TreeFolder is what stands directly in a project folder, folders first.
type TreeFolder struct {
	Entries []TreeEntry `json:"entries"`
	More    bool        `json:"more,omitzero"`
}

const (
	treeLimit = 1000 // rows of one folder
	hitLimit  = 5    // lines a person is shown of one file
)

// ProjectTree reads the folders a person opened, each by its slash path in the project.
// One that is gone is left out.
func (e *Engine) ProjectTree(ctx context.Context, repo string, dirs []string) (map[string]TreeFolder, error) {
	root, real, closed, err := e.openProject(repo)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	tree := make(map[string]TreeFolder, len(dirs))
	for _, dir := range dirs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		folder, err := readTreeFolder(root, dir, closed)
		if dir != "" && errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		tree[dir] = folder
	}
	if err := markIgnored(ctx, real, tree); err != nil {
		e.Report(lang.Textf("Git이 무시하는 파일을 확인하지 못함: %s", repo), err)
	}
	return tree, nil
}

func readTreeFolder(root *os.File, dir string, closed map[string]bool) (TreeFolder, error) {
	out := TreeFolder{Entries: []TreeEntry{}}
	folder := root
	if dir != "" {
		if !filepath.IsLocal(filepath.FromSlash(dir)) {
			return out, lang.Errorf("프로젝트 밖의 폴더: %s", dir)
		}
		var err error
		if folder, err = fileio.OpenLocal(root, dir, true); err != nil {
			return out, err
		}
		defer folder.Close()
	}
	entries, err := folder.ReadDir(-1)
	if err != nil {
		return out, err
	}
	for _, entry := range entries {
		// A link is a row like a file; opening it says where it leads if that is no file.
		if !entry.IsDir() && !entry.Type().IsRegular() && entry.Type()&os.ModeSymlink == 0 {
			continue
		}
		if strings.EqualFold(entry.Name(), ".git") || closed[fileio.NormalizedPath(path.Join(dir, entry.Name()))] {
			continue
		}
		out.Entries = append(out.Entries, TreeEntry{Name: entry.Name(), Dir: entry.IsDir()})
	}
	slices.SortFunc(out.Entries, func(a, b TreeEntry) int {
		if a.Dir != b.Dir {
			if a.Dir {
				return -1
			}
			return 1
		}
		return cmp.Or(strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.Name, b.Name))
	})
	if len(out.Entries) > treeLimit {
		out.Entries, out.More = out.Entries[:treeLimit], true
	}
	return out, nil
}

// markIgnored asks each repository once: a folder of a project can be one of its own.
func markIgnored(ctx context.Context, real string, tree map[string]TreeFolder) error {
	type asked struct {
		input bytes.Buffer
		rows  map[string]*TreeEntry
	}
	repos := make(map[string]*asked)
	for dir, folder := range tree {
		at := filepath.Join(real, filepath.FromSlash(dir))
		top, err := gitTop(at)
		if err != nil {
			return err
		}
		if top == "" {
			continue
		}
		prefix, err := filepath.Rel(top, at)
		if err != nil {
			return err
		}
		repo := repos[top]
		if repo == nil {
			repo = &asked{rows: make(map[string]*TreeEntry)}
			repos[top] = repo
		}
		for i := range folder.Entries {
			name := path.Join(filepath.ToSlash(prefix), folder.Entries[i].Name)
			repo.rows[name] = &folder.Entries[i]
			repo.input.WriteString(name)
			repo.input.WriteByte(0)
		}
	}
	var failed error
	for top, repo := range repos {
		out, err := readProjectGit(ctx, top, &repo.input, "check-ignore", "-z", "--stdin")
		if e, ok := errors.AsType[*exec.ExitError](err); err != nil && (!ok || e.ExitCode() != 1) {
			failed = errors.Join(failed, err)
			continue
		}
		for name := range strings.SplitSeq(string(out), "\x00") {
			if row := repo.rows[name]; row != nil {
				row.Ignored = true
			}
		}
	}
	return failed
}

// ProjectChanged lists what is not committed, by its slash path in the project. The path of a folder that
// Git does not know ends with a slash and stands for all in it.
func (e *Engine) ProjectChanged(ctx context.Context, repo string) ([]string, error) {
	root, real, _, err := e.openProject(repo)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	changed := []string{}
	top, err := gitTop(real)
	if err != nil || top == "" {
		return changed, err
	}
	out, err := readProjectGit(ctx, real, nil, "status", "--porcelain", "-z", "--no-renames", "--untracked-files=normal", "--ignore-submodules=dirty", "--", ".")
	if gitops.NotRepository(err) {
		return changed, nil
	}
	if err != nil {
		return nil, err
	}
	prefix, err := filepath.Rel(top, real)
	if err != nil {
		return nil, err
	}
	if prefix = filepath.ToSlash(prefix) + "/"; prefix == "./" {
		prefix = ""
	}
	for line := range strings.SplitSeq(string(out), "\x00") {
		// Two letters say how it changed. A project in a folder that Git does not know is none of its business.
		if len(line) > 3 && len(line) > 3+len(prefix) && strings.HasPrefix(line[3:], prefix) {
			changed = append(changed, line[3+len(prefix):])
		}
	}
	return changed, nil
}

// ProjectSearch finds words in the files of a project, whatever their case.
func (e *Engine) ProjectSearch(ctx context.Context, repo, words string) (*sandbox.SearchResult, error) {
	root, _, closed, err := e.openProject(repo)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	open := func(name string) (bool, error) {
		rel, err := filepath.Rel(repo, name)
		if err != nil {
			return false, err
		}
		for at := fileio.NormalizedPath(rel); at != "."; at = filepath.Dir(at) {
			if closed[at] {
				return false, nil
			}
		}
		// A link could lead to another machine.
		info, err := os.Lstat(name)
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return err == nil && info.Mode().IsRegular(), err
	}
	return search(ctx, repo, e.Profile, "(?i)"+regexp.QuoteMeta(words), repo, "", 0, hitLimit, open)
}

// openProject opens a folder whose files a person looks through. closed holds the paths in it that stay shut.
func (e *Engine) openProject(repo string) (root *os.File, real string, closed map[string]bool, err error) {
	if !filepath.IsAbs(repo) {
		return nil, "", nil, lang.Errorf("프로젝트 절대 경로가 필요함")
	}
	if real, err = fileio.ResolveLinks(repo); err != nil {
		return nil, "", nil, err
	}
	protected, err := e.protectedPaths(real)
	if err != nil {
		return nil, "", nil, err
	}
	if root, err = openProjectDir(real); err != nil {
		return nil, "", nil, lang.Errorf("프로젝트 폴더를 열 수 없음: %s: %w", repo, err)
	}
	closed = make(map[string]bool, len(protected))
	for _, path := range protected {
		closed[fileio.NormalizedPath(path)] = true
	}
	return root, real, closed, nil
}

// gitTop finds the folder of the repository a folder is in, empty when it is in none.
func gitTop(dir string) (string, error) {
	for ; ; dir = filepath.Dir(dir) {
		_, err := os.Lstat(filepath.Join(dir, ".git"))
		if err == nil {
			return dir, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		if filepath.Dir(dir) == dir {
			return "", nil
		}
	}
}

// readProjectGit reads what the project's Git says without writing to the repository.
func readProjectGit(ctx context.Context, dir string, input *bytes.Buffer, args ...string) ([]byte, error) {
	return projectGit(ctx, dir, input, append([]string{"--no-optional-locks"}, args...)...)
}
func projectGit(ctx context.Context, dir string, input *bytes.Buffer, args ...string) ([]byte, error) {
	cmd, err := gitops.ProjectCommand(ctx, dir, append([]string{"-c", "core.fsmonitor=false"}, args...)...)
	if err != nil {
		return nil, err
	}
	if input != nil {
		cmd.Stdin = input
	}
	out, err := cmd.Output()
	if e, ok := errors.AsType[*exec.ExitError](err); ok {
		return out, gitops.CommandError(args, err, e.Stderr)
	}
	return out, err
}
