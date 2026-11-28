package gitops

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// WorktreeFiles returns the sorted, unique slash paths of existing tracked
// and non-ignored untracked files relative to root, which must be in a worktree.
// Cacheable Go tests must not select their inputs with this list: the test
// cache cannot see the index, .gitignore, .git/info/exclude, or global
// excludes read by the Git subprocess.
func WorktreeFiles(ctx context.Context, root string) ([]string, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	executable, err := gitExecutable()
	if err != nil {
		return nil, err
	}
	r := &Repo{executable: executable, refs: &refNames{}}
	inside, err := r.run(ctx, root, nil, nil, "rev-parse", "--is-inside-work-tree")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(string(inside)) != "true" {
		return nil, errors.New("root must be in a Git worktree")
	}
	var out bytes.Buffer
	if _, _, err := r.executeGit(ctx, root, nil, nil, &out, outputLimit/2, "ls-files", "-z", "--cached", "--others", "--exclude-standard"); err != nil {
		return nil, err
	}
	names := nulNames(out.Bytes())
	slices.Sort(names)
	files := names[:0]
	for _, name := range slices.Compact(names) {
		exists, err := worktreeFileExists(root, name)
		if err != nil {
			return nil, err
		}
		if exists {
			files = append(files, name)
		}
	}
	return files, nil
}

// An indexed directory can have been replaced by a symlink or file. Do not
// descend through it, but keep symlink entries themselves for the consumers.
func worktreeFileExists(dir, name string) (bool, error) {
	if strings.HasSuffix(name, "/") {
		return false, nil // Git reports an untracked embedded repository as a directory.
	}
	for {
		part, rest, hasChild := strings.Cut(name, "/")
		dir = filepath.Join(dir, part)
		info, err := os.Lstat(dir)
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if !hasChild {
			return !info.IsDir(), nil
		}
		if !info.IsDir() {
			return false, nil
		}
		name = rest
	}
}

func (r *Repo) BaseTreeFiles(ctx context.Context, commit string) ([]string, error) {
	if err := commitID(commit); err != nil {
		return nil, err
	}
	data, err := r.run(ctx, r.path, nil, nil, "ls-tree", "-r", "--name-only", "-z", commit)
	if err != nil {
		return nil, fmt.Errorf("list base tree files: %w", err)
	}
	if len(data) == 0 {
		return []string{}, nil
	}
	return strings.Split(strings.TrimSuffix(string(data), "\x00"), "\x00"), nil
}

// Only the named production blobs change; regression tests stay in the candidate tree.
func (r *Repo) BaseCheckCommit(ctx context.Context, candidate, base string, files []string) (commit string, err error) {
	for _, id := range []string{candidate, base} {
		if err := commitID(id); err != nil {
			return "", err
		}
	}
	if len(files) == 0 {
		return "", errors.New("base check requires production files")
	}
	var updates bytes.Buffer
	for _, file := range files {
		if err := treeFilePath(file); err != nil {
			return "", err
		}
		updates.WriteString("0 0000000000000000000000000000000000000000\t" + file + "\x00")
	}
	dir, env, err := r.temporaryIndex()
	if err != nil {
		return "", err
	}
	defer func() {
		if cleanup := os.RemoveAll(dir); cleanup != nil {
			err = errors.Join(err, fmt.Errorf("remove base check temporary index: %w", cleanup))
		}
	}()
	if _, err := r.run(ctx, r.path, nil, env, "read-tree", candidate); err != nil {
		return "", err
	}
	args := append([]string{"--literal-pathspecs", "ls-tree", "-z", base, "--"}, files...)
	entries, err := r.run(ctx, r.path, nil, env, args...)
	if err != nil {
		return "", err
	}
	for _, entry := range bytes.Split(entries, []byte{0}) {
		if len(entry) != 0 && !bytes.Contains(bytes.SplitN(entry, []byte{'\t'}, 2)[0], []byte(" blob ")) {
			return "", errors.New("base check path must name a blob")
		}
	}
	updates.Write(entries)
	if _, err := r.run(ctx, r.path, &updates, env, "update-index", "-z", "--index-info"); err != nil {
		return "", err
	}
	tree, err := r.run(ctx, r.path, nil, env, "write-tree")
	if err != nil {
		return "", err
	}
	out, err := r.run(ctx, r.path, strings.NewReader("Theora adjacent base check\n"), env, "-c", "user.name=Theora Implementer", "-c", "user.email=theora@local", "commit-tree", strings.TrimSpace(string(tree)), "-p", candidate, "-F", "-")
	return strings.TrimSpace(string(out)), err
}

func (r *Repo) temporaryIndex() (string, []string, error) {
	root := filepath.Join(r.path, ".theora")
	if err := os.MkdirAll(root, 0700); err != nil {
		return "", nil, err
	}
	dir, err := os.MkdirTemp(root, "index-")
	if err != nil {
		return "", nil, fmt.Errorf("temporary index directory: %w", err)
	}
	return dir, []string{"GIT_INDEX_FILE=" + filepath.Join(dir, "index")}, nil
}

// OpenWorktree resolves either a main checkout or linked worktree to its main
// checkout root and returns a read-capable Repo together with that main root.
func OpenWorktree(ctx context.Context, worktreeDir, branch string) (*Repo, string, error) {
	dir, err := physicalPath(worktreeDir)
	if err != nil {
		return nil, "", fmt.Errorf("physical worktree path: %w", err)
	}
	if branch == "" {
		branch = "main"
	}
	if err := validateBranchName(branch); err != nil {
		return nil, "", err
	}
	executable, err := gitExecutable()
	if err != nil {
		return nil, "", err
	}
	probe := &Repo{executable: executable, refs: &refNames{valid: map[string]bool{}}}
	out, err := probe.run(ctx, dir, nil, nil, "rev-parse", "--is-inside-work-tree", "--git-common-dir")
	if err != nil {
		return nil, "", err
	}
	lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(string(out), "\r\n", "\n")), "\n")
	if len(lines) < 2 || strings.TrimSpace(lines[0]) != "true" {
		return nil, "", errors.New("path must be inside a Git worktree")
	}
	gitDir := strings.TrimSpace(lines[1])
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(dir, gitDir)
	}
	gitDir = filepath.Clean(gitDir)
	info, err := os.Stat(gitDir)
	if err != nil || !info.IsDir() || filepath.Base(gitDir) != ".git" {
		return nil, "", errors.New("main checkout requires a .git directory")
	}
	mainRoot, err := physicalPath(filepath.Dir(gitDir))
	if err != nil {
		return nil, "", fmt.Errorf("physical main root: %w", err)
	}
	r := &Repo{path: mainRoot, branch: branch, executable: executable, refs: &refNames{valid: map[string]bool{}}}
	return r, mainRoot, nil
}

func validateBranchName(branch string) error {
	if branch == "" || strings.HasPrefix(branch, "-") || strings.HasPrefix(branch, "/") || strings.HasSuffix(branch, "/") {
		return fmt.Errorf("invalid branch name: %q", branch)
	}
	if strings.Contains(branch, "..") || strings.Contains(branch, "@{") || strings.ContainsAny(branch, " \t\r\n\x00\\:?*[]~^") {
		return fmt.Errorf("invalid branch name: %q", branch)
	}
	return nil
}

// MergeBase returns the common ancestor commit between the integration branch
// (preferring its configured upstream, falling back to refs/heads/<branch>)
// and worktreeDir's HEAD.
func (r *Repo) MergeBase(ctx context.Context, worktreeDir string) (string, error) {
	dir, err := physicalPath(worktreeDir)
	if err != nil {
		return "", fmt.Errorf("physical worktree path: %w", err)
	}
	if err := validateBranchName(r.branch); err != nil {
		return "", err
	}
	out, err := r.run(ctx, dir, nil, nil, "merge-base", r.branch+"@{upstream}", "HEAD")
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		out, err = r.run(ctx, dir, nil, nil, "merge-base", "refs/heads/"+r.branch, "HEAD")
		if err != nil {
			return "", fmt.Errorf("merge-base: %w", err)
		}
	}
	id := strings.TrimSpace(string(out))
	if err := commitID(id); err != nil {
		return "", fmt.Errorf("merge-base commit: %w", err)
	}
	return id, nil
}

// ExtractTree streams commit via git archive --format=tar into destDir using
// os.OpenRoot, extracting only regular files and directories without creating
// a worktree or touching Git refs or index state.
func (r *Repo) ExtractTree(ctx context.Context, commit, destDir string) error {
	if err := commitID(commit); err != nil {
		return err
	}
	if err := os.MkdirAll(destDir, 0700); err != nil {
		return err
	}
	root, err := os.OpenRoot(destDir)
	if err != nil {
		return err
	}
	defer root.Close()
	pr, pw := io.Pipe()
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	gitDone := make(chan error, 1)
	go func() {
		_, _, gitErr := r.executeGit(runCtx, r.path, nil, nil, pw, outputLimit/2, "archive", "--format=tar", commit)
		_ = pw.CloseWithError(gitErr)
		gitDone <- gitErr
	}()
	extractErr := extractTarToRoot(root, pr)
	if extractErr != nil {
		cancel()
		_ = pr.CloseWithError(extractErr)
		gitErr := <-gitDone
		if gitErr != nil && !errors.Is(gitErr, context.Canceled) {
			return gitErr
		}
		return extractErr
	}
	_, _ = io.Copy(io.Discard, pr)
	_ = pr.Close()
	return <-gitDone
}

func extractTarToRoot(root *os.Root, reader io.Reader) error {
	tr := tar.NewReader(reader)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := extractTarEntry(root, hdr, tr); err != nil {
			return err
		}
	}
}

func extractTarEntry(root *os.Root, hdr *tar.Header, tr io.Reader) error {
	if hdr.Typeflag == tar.TypeXGlobalHeader || hdr.Typeflag == tar.TypeXHeader {
		return nil
	}
	name := path.Clean(strings.ReplaceAll(hdr.Name, `\`, "/"))
	if name == "." || name == "" {
		return nil
	}
	if strings.HasPrefix(name, "/") || name == ".." || strings.HasPrefix(name, "../") {
		return fmt.Errorf("archive entry escapes root: %q", hdr.Name)
	}
	switch hdr.Typeflag {
	case tar.TypeDir:
		return root.MkdirAll(name, 0755)
	case tar.TypeReg, tar.TypeRegA:
		return writeTarFile(root, name, hdr.Mode, tr)
	default:
		return nil
	}
}

func writeTarFile(root *os.Root, name string, mode int64, tr io.Reader) error {
	if dir := path.Dir(name); dir != "." {
		if err := root.MkdirAll(dir, 0755); err != nil {
			return err
		}
	}
	perm := (os.FileMode(mode) & 0755) | 0600
	file, err := root.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(file, tr)
	return errors.Join(copyErr, file.Close())
}
