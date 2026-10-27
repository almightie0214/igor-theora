package gitops

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type WikiFile struct {
	Kind string // file, symlink, or other; links contain the target, not its contents.
	Data []byte
}

func (r *Repo) WikiAt(ctx context.Context, commit string) (map[string]WikiFile, error) {
	if err := commitID(commit); err != nil {
		return nil, err
	}
	out, err := r.run(ctx, r.path, nil, nil, "ls-tree", "-r", "-z", commit, "--", "docs/wiki")
	if err != nil {
		return nil, err
	}
	files := map[string]WikiFile{}
	for _, entry := range nulNames(out) {
		header, name, _ := strings.Cut(entry, "\t")
		fields := strings.Fields(header)
		file := WikiFile{Kind: "other"}
		switch fields[0] {
		case "100644", "100755":
			file.Kind = "file"
		case "120000":
			file.Kind = "symlink"
		}
		if fields[1] == "blob" {
			file.Data, err = r.run(ctx, r.path, nil, nil, "cat-file", "blob", fields[2])
			if err != nil {
				return nil, err
			}
		}
		files[name] = file
	}
	return files, nil
}

func (r *Repo) wikiTree(ctx context.Context, worktree string) (string, error) {
	path, err := r.treePath(worktree)
	if err != nil {
		return "", err
	}
	if filepath.Base(path) != "wiki" {
		return "", errors.New("wiki operation requires the wiki worktree")
	}
	return path, r.ownedTree(ctx, path, "")
}

func (r *Repo) WikiWorktree(ctx context.Context, worktree string) (map[string]WikiFile, error) {
	path, err := r.wikiTree(ctx, worktree)
	if err != nil {
		return nil, err
	}
	kinds, err := r.wikiIndexKinds(ctx, path)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	info, err := root.Lstat("docs")
	if os.IsNotExist(err) {
		return map[string]WikiFile{}, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("wiki parent must be a directory without links")
	}
	files := map[string]WikiFile{}
	info, err = root.Lstat("docs/wiki")
	if os.IsNotExist(err) {
		return files, nil
	}
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := root.Readlink("docs/wiki")
		files["docs/wiki"] = WikiFile{Kind: "symlink", Data: []byte(target)}
		return files, err
	}
	err = fs.WalkDir(root.FS(), "docs/wiki", func(name string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		info, err := root.Lstat(name)
		if err != nil {
			return err
		}
		if info.IsDir() {
			if kind := kinds[name]; kind != "" && kind != "file" {
				files[name] = WikiFile{Kind: kind}
				return fs.SkipDir
			}
			return nil
		}
		file := WikiFile{Kind: "other"}
		switch {
		case info.Mode().IsRegular():
			file.Kind = "file"
			if kind := kinds[name]; kind != "" {
				file.Kind = kind
			}
			file.Data, err = root.ReadFile(name)
		case info.Mode()&os.ModeSymlink != 0:
			file.Kind = "symlink"
			var target string
			target, err = root.Readlink(name)
			file.Data = []byte(target)
		}
		files[name] = file
		return err
	})
	return files, err
}

// Git can check out a symlink as a regular file when core.symlinks is false.
func (r *Repo) wikiIndexKinds(ctx context.Context, path string) (map[string]string, error) {
	out, err := r.run(ctx, path, nil, nil, "ls-files", "--stage", "-z", "--", "docs/wiki")
	if err != nil {
		return nil, err
	}
	kinds := map[string]string{}
	for _, entry := range nulNames(out) {
		header, name, _ := strings.Cut(entry, "\t")
		fields := strings.Fields(header)
		if len(fields) != 3 || fields[2] != "0" {
			return nil, errors.New("wiki index must be resolved")
		}
		kind := "other"
		switch fields[0] {
		case "100644", "100755":
			kind = "file"
		case "120000":
			kind = "symlink"
		}
		kinds[name] = kind
	}
	return kinds, nil
}

func (r *Repo) CommitWiki(ctx context.Context, worktree, base string, run int64, goals []string) (string, error) {
	if err := commitID(base); err != nil {
		return "", err
	}
	if run < 1 || len(goals) == 0 {
		return "", errors.New("wiki commit requires a run and goals")
	}
	for _, goal := range goals {
		if err := designGoalID(goal); err != nil {
			return "", err
		}
	}
	path, err := r.wikiTree(ctx, worktree)
	if err != nil {
		return "", err
	}
	if err := wikiIgnore(path); err != nil {
		return "", err
	}
	if err := r.stageWiki(ctx, path); err != nil {
		return "", err
	}
	message := "Wiki " + strconv.FormatInt(run, 10) + "\n\nWiki-Base: " + base + "\nWiki-Goals: " + strings.Join(goals, " ")
	if _, err := r.run(ctx, path, strings.NewReader(message), nil, "-c", "user.name=Theora Librarian", "-c", "user.email=theora@local", "commit", "--allow-empty", "--only", "-q", "-F", "-", "--", "docs/wiki"); err != nil {
		return "", err
	}
	out, err := r.run(ctx, path, nil, nil, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	commit := strings.TrimSpace(string(out))
	if _, err := r.run(ctx, path, nil, nil, "update-ref", "--no-deref", "refs/theora-wiki/"+strconv.FormatInt(run, 10), commit); err != nil {
		return "", err
	}
	return commit, nil
}

func (r *Repo) stageWiki(ctx context.Context, path string) error {
	if _, err := r.run(ctx, path, nil, nil, "--literal-pathspecs", "add", "-A", "--", "docs/wiki"); err != nil {
		return err
	}
	untracked, err := r.run(ctx, path, nil, nil, "ls-files", "--others", "-z", "--", "docs/wiki")
	if err != nil {
		return err
	}
	for _, name := range nulNames(untracked) {
		if strings.HasSuffix(name, ".md") || name == "docs/wiki/.gitignore" {
			return errors.New("wiki files were excluded from the index")
		}
	}
	out, err := r.run(ctx, path, nil, nil, "diff", "--cached", "--raw", "-z", "--no-renames", "--ignore-submodules=none", "HEAD", "--", "docs/wiki")
	if err != nil {
		return err
	}
	entries := nulNames(out)
	for i := 0; i < len(entries); i += 2 {
		fields := strings.Fields(strings.TrimPrefix(entries[i], ":"))
		for _, mode := range fields[:2] {
			if mode != "000000" && mode != "100644" && mode != "100755" {
				return errors.New("wiki changes must be regular files")
			}
		}
	}
	return nil
}

func (r *Repo) ReleaseWiki(ctx context.Context, run int64) error {
	if run < 1 {
		return errors.New("wiki release requires a run")
	}
	_, err := r.run(ctx, r.path, nil, nil, "update-ref", "--no-deref", "-d", "refs/theora-wiki/"+strconv.FormatInt(run, 10))
	return err
}

func wikiIgnore(path string) error {
	root, err := os.OpenRoot(path)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, dir := range []string{"docs", "docs/wiki"} {
		info, err := root.Lstat(dir)
		if os.IsNotExist(err) {
			err = root.Mkdir(dir, 0700)
		} else if err == nil && !info.IsDir() {
			return errors.New("wiki parent must be a directory without links")
		}
		if err != nil {
			return err
		}
	}
	const name = "docs/wiki/.gitignore"
	if _, err := root.Lstat(name); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	file, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = file.WriteString(".obsidian/\n")
	return errors.Join(err, file.Close())
}

func (r *Repo) CherryPickWiki(ctx context.Context, head, commit string) (string, error) {
	if err := commitID(commit); err != nil {
		return "", err
	}
	path, err := r.PrepareGoalDesign(ctx, head)
	if err != nil {
		return "", err
	}
	_, err = r.run(ctx, path, nil, nil, "-c", "user.name=Theora Librarian", "-c", "user.email=theora@local", "cherry-pick", "--allow-empty", "--keep-redundant-commits", commit)
	if err != nil {
		files, readErr := r.run(ctx, path, nil, nil, "diff", "--name-only", "--diff-filter=U", "-z")
		if readErr != nil || len(files) == 0 {
			return "", errors.Join(err, readErr)
		}
		_, abortErr := r.run(ctx, path, nil, nil, "cherry-pick", "--abort")
		return "", errors.Join(&ErrMergeConflict{Files: nulNames(files)}, abortErr)
	}
	out, err := r.run(ctx, path, nil, nil, "rev-parse", "HEAD")
	return strings.TrimSpace(string(out)), err
}

func (r *Repo) WikiHistory(ctx context.Context, head string) (map[string]bool, string, error) {
	if err := commitID(head); err != nil {
		return nil, "", err
	}
	out, err := r.run(ctx, r.path, nil, nil, "log", "--date-order", "--extended-regexp", "--grep=^Wiki [1-9][0-9]*$", "--format=%s%x00%(trailers:key=Wiki-Goals,valueonly)%x00%(trailers:key=Wiki-Base,valueonly)%x00", head, "--")
	if err != nil {
		return nil, "", err
	}
	goals, base, latest := map[string]bool{}, "", true
	fields := strings.Split(string(out), "\x00")
	for i := 0; i+2 < len(fields); i += 3 {
		run, ok := strings.CutPrefix(strings.TrimPrefix(fields[i], "\n"), "Wiki ")
		if !ok || !decimalID(run) {
			continue
		}
		if latest {
			base, latest = strings.TrimSpace(fields[i+2]), false
		}
		for _, goal := range strings.Fields(fields[i+1]) {
			goals[goal] = true
		}
	}
	return goals, base, nil
}
