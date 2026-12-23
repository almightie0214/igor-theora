package conversation

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/linediff"
	"github.com/almightie0214/igor-theora/core/snapshot"
)

// gitChanges compares two points that the project's Git knows. Git compares them itself: it alone knows how the
// project keeps its line ends and which filters its files pass. It starts no program for a comparison or a view.
type gitChanges struct {
	dir string
	// between is what git diff compares. With the files now, those Git does not know yet come too.
	between []string
	now     bool
}

var commitName = regexp.MustCompile(`^[0-9a-f]{7,64}$`)

func gitDifference(ctx context.Context, repo, kind, name string) (difference, error) {
	dir, err := fileio.ResolveLinks(repo)
	if err != nil {
		return nil, err
	}
	top, err := gitTop(dir)
	if err != nil {
		return nil, err
	}
	if top == "" {
		return nil, lang.Errorf("Git 저장소가 아닙니다")
	}
	switch kind {
	case "work", "staged":
		last, err := lastCommit(ctx, dir)
		if kind == "staged" {
			return &gitChanges{dir: dir, between: []string{"--cached", last}}, err
		}
		return &gitChanges{dir: dir, between: []string{last}, now: true}, err
	case "commit":
		if !commitName.MatchString(name) {
			return nil, os.ErrNotExist
		}
		commit, err := commitID(ctx, dir, name)
		if err != nil {
			return nil, err
		}
		if commit == "" {
			return nil, os.ErrNotExist
		}
		before, err := commitID(ctx, dir, commit+"^1")
		if before == "" {
			before = gitops.EmptyTree(commit)
		}
		return &gitChanges{dir: dir, between: []string{before, commit}}, err
	case "base":
		from, err := leftAt(ctx, dir, name)
		return &gitChanges{dir: dir, between: []string{from}, now: true}, err
	}
	return nil, os.ErrNotExist
}

// commitID gives the full name of a commit, empty when there is none.
func commitID(ctx context.Context, dir, name string) (string, error) {
	out, err := readProjectGit(ctx, dir, nil, "rev-parse", "--verify", "--quiet", name+"^{commit}")
	if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() == 1 {
		return "", nil
	}
	return strings.TrimSpace(string(out)), err
}

// lastCommit names the commit in use, or an empty tree before the first one.
func lastCommit(ctx context.Context, dir string) (string, error) {
	commit, err := commitID(ctx, dir, "HEAD")
	if commit != "" || err != nil {
		return commit, err
	}
	format, err := readProjectGit(ctx, dir, nil, "rev-parse", "--show-object-format")
	if strings.TrimSpace(string(format)) == "sha256" {
		return gitops.EmptyTree(strings.Repeat("0", 64)), err
	}
	return gitops.EmptyTree(""), err
}

// leftAt finds the last commit that the one in use shares with a branch, here or of a remote.
func leftAt(ctx context.Context, dir, branch string) (string, error) {
	for _, place := range []string{"refs/heads/", "refs/remotes/"} {
		commit, err := commitID(ctx, dir, place+branch)
		if err != nil {
			return "", err
		}
		if commit == "" {
			continue
		}
		out, err := readProjectGit(ctx, dir, nil, "merge-base", "HEAD", commit)
		if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() == 1 {
			return "", lang.Errorf("%s 브랜치와 함께 지나온 커밋이 없습니다", branch)
		}
		return strings.TrimSpace(string(out)), err
	}
	return "", lang.Errorf("%s 브랜치가 없습니다", branch)
}

// diff is a git diff that no setting of the person changes the form of.
func (d *gitChanges) diff(paths []string, options ...string) []string {
	args := []string{"--literal-pathspecs", "-c", "core.quotePath=false", "-c", "diff.suppressBlankEmpty=false",
		"diff", "--no-ext-diff", "--no-textconv", "--no-color", "--no-renames", "--relative", "--ignore-submodules=dirty", "--submodule=short",
		"--src-prefix=a/", "--dst-prefix=b/", "--inter-hunk-context=0", "--no-abbrev"}
	return slices.Concat(args, options, d.between, []string{"--"}, paths)
}

// gitEntry is a file as git diff --raw tells it. A blob is all zeros when the file is there and not in Git.
type gitEntry struct {
	ChangedFile
	mode   [2]string
	blob   [2]string
	loose  bool // Git does not know it
	status string
}

// entries lists the files that differ, all or those of the paths.
func (d *gitChanges) entries(ctx context.Context, paths ...string) ([]gitEntry, error) {
	out, err := readProjectGit(ctx, d.dir, nil, d.diff(paths, "--raw", "--numstat", "-z")...)
	if err != nil {
		return nil, err
	}
	list, err := parseEntries(string(out))
	if err != nil {
		return nil, err
	}
	known := map[string]bool{}
	for i := range list {
		known[list[i].Path] = true
		if err := list[i].read(d.dir); err != nil {
			return nil, err
		}
	}
	if !d.now {
		return list, nil
	}
	loose, err := readProjectGit(ctx, d.dir, nil, append([]string{"--literal-pathspecs", "ls-files", "-z", "--others", "--exclude-standard", "--"}, paths...)...)
	for _, path := range strings.Split(string(loose), "\x00") {
		// A folder is a repository of its own.
		if path == "" || strings.HasSuffix(path, "/") || known[path] {
			continue
		}
		var f fileLines
		if f, _, err = d.loose(ctx, path); err != nil {
			return nil, err
		}
		list = append(list, gitEntry{ChangedFile: f.ChangedFile, loose: true})
	}
	slices.SortStableFunc(list, func(a, b gitEntry) int { return strings.Compare(a.Path, b.Path) })
	return list, err
}

// parseEntries reads the answer of git diff --raw --numstat -z: the files, and then how many lines of each changed.
func parseEntries(out string) ([]gitEntry, error) {
	var list []gitEntry
	at := map[string]int{}
	for fields := strings.Split(out, "\x00"); len(fields) > 1; fields = fields[1:] {
		if head, ok := strings.CutPrefix(fields[0], ":"); ok {
			parts := strings.Split(head, " ")
			if len(parts) != 5 {
				return nil, lang.Errorf("Git의 답을 읽을 수 없음: %q", fields[0])
			}
			e := gitEntry{mode: [2]string(parts[:2]), blob: [2]string(parts[2:4]), status: parts[4]}
			e.Path, e.Picture = fields[1], isPicture(fields[1])
			e.Kind = map[string]string{"A": "new", "D": "gone"}[e.status]
			// A file in conflict is told twice.
			if i, twice := at[e.Path]; !twice {
				at[e.Path] = len(list)
				list = append(list, e)
			} else if list[i].status == "U" {
				list[i] = e
			}
			fields = fields[1:]
			continue
		}
		counts := strings.SplitN(fields[0], "\t", 3)
		if len(counts) != 3 {
			continue
		}
		added, errA := strconv.Atoi(counts[0])
		deleted, errD := strconv.Atoi(counts[1])
		if i, ok := at[counts[2]]; ok && errA == nil && errD == nil {
			list[i].Added, list[i].Deleted = &added, &deleted
		}
	}
	return list, nil
}

// read adds what Git does not tell: what is in the file now, where that is a side of the change, and who wrote it.
func (e *gitEntry) read(dir string) error {
	s, err := diskState(diskPath(dir, e.Path))
	if err != nil {
		return err
	}
	var sides []string
	for i, blob := range e.blob {
		mode := given(e.mode[i])
		if blob = given(blob); blob == "" && mode != "" {
			blob = s.id
		}
		sides = append(sides, mode, blob)
	}
	e.Made, e.Sum = madeByProgram(s.data), sumOf(sides...)
	return nil
}

// given is a mode or a blob that Git names, which writes zeros for none.
func given(name string) string {
	if strings.Trim(name, "0") == "" {
		return ""
	}
	return name
}

// loose reads a file that Git does not know, and its mode.
func (d *gitChanges) loose(ctx context.Context, path string) (fileLines, string, error) {
	s, err := diskState(diskPath(d.dir, path))
	if err != nil {
		return fileLines{}, "", err
	}
	f, err := linesOf(ctx, path, "new", "", nil, s.data, !s.held)
	f.Sum = sumOf("", "", s.mode, s.id)
	return f, s.mode, err
}

func (d *gitChanges) files(ctx context.Context) ([]ChangedFile, error) {
	list, err := d.entries(ctx)
	files := make([]ChangedFile, len(list))
	for i, e := range list {
		files[i] = e.ChangedFile
	}
	return files, err
}

func (d *gitChanges) lines(ctx context.Context, path string) (fileLines, error) {
	f := fileLines{ChangedFile: ChangedFile{FileCount: snapshot.FileCount{Path: path}}}
	list, err := d.entries(ctx, path)
	if err != nil || len(list) != 1 {
		return f, err
	}
	if list[0].loose {
		f, _, err = d.loose(ctx, path)
		return f, err
	}
	f.ChangedFile = list[0].ChangedFile
	if f.Kind == "" && list[0].mode[0] != list[0].mode[1] {
		f.mode = "old mode " + list[0].mode[0] + "\nnew mode " + list[0].mode[1] + "\n"
	}
	if f.Added == nil {
		return f, nil
	}
	// Every line of both sides stands in a patch with that much around each change.
	text, err := d.capped(ctx, 2*readLimit, d.diff([]string{path}, "--unified="+strconv.Itoa(readLimit))...)
	if errors.Is(err, errTooLarge) {
		f.Large, f.Added, f.Deleted = true, nil, nil
		return f, nil
	}
	f.lines = linediff.Read(string(text))
	return f, err
}

func (d *gitChanges) patch(ctx context.Context, path string) (string, error) {
	var paths []string
	if path != "" {
		paths = []string{path}
	}
	list, err := d.entries(ctx, paths...)
	if err != nil {
		return "", err
	}
	text, err := readProjectGit(ctx, d.dir, nil, d.diff(paths, "--unified=3")...)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	for i, file := range strings.Split("\n"+string(text), "\ndiff --git ") {
		// Of a binary file Git says only that it differs.
		if i > 0 && !strings.Contains(file, "\nBinary files ") {
			out.WriteString("diff --git " + strings.TrimSuffix(file, "\n") + "\n")
		}
	}
	for _, e := range list {
		if !e.loose || !inPatch(e.ChangedFile) {
			continue
		}
		f, mode, err := d.loose(ctx, e.Path)
		if err != nil {
			return "", err
		}
		out.WriteString(filePatch(f, mode))
	}
	return out.String(), nil
}

func (d *gitChanges) side(ctx context.Context, path string, after bool) ([]byte, error) {
	list, err := d.entries(ctx, path)
	if err != nil {
		return nil, err
	}
	i := 0
	if after {
		i = 1
	}
	if len(list) != 1 || list[0].loose && !after || !list[0].loose && given(list[0].mode[i]) == "" {
		return nil, os.ErrNotExist
	}
	if blob := given(list[0].blob[i]); blob != "" {
		return d.capped(ctx, sideLimit, "cat-file", "blob", blob)
	}
	file, err := readCapped(filepath.Join(d.dir, filepath.FromSlash(path)), sideLimit)
	if err == nil && file.Size > sideLimit {
		err = errTooLarge
	}
	return file.Data, err
}

// capped reads what Git says up to a limit, and stops Git when it says more.
func (d *gitChanges) capped(ctx context.Context, limit int64, args ...string) ([]byte, error) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	cmd, err := gitops.ProjectCommand(ctx, d.dir, append([]string{"-c", "core.fsmonitor=false", "--no-optional-locks"}, args...)...)
	if err != nil {
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(out, limit+1))
	if int64(len(data)) > limit {
		stop()
		_ = cmd.Wait() // It was stopped.
		return nil, errTooLarge
	}
	if waitErr := cmd.Wait(); err == nil && waitErr != nil {
		err = gitops.CommandError(args, waitErr, stderr.Bytes())
	}
	return data, err
}
