package conversation

import (
	"bytes"
	"cmp"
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
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/linediff"
	"github.com/almightie0214/igor-theora/core/snapshot"
)

// gitChanges compares two points that the project's Git knows. Git compares them itself: it alone knows how the
// project keeps its line ends and which filters its files pass. Those filters are programs that the project's Git
// settings name: gitops.ProjectCommand refuses what a model may have written there.
type gitChanges struct {
	dir string
	// between is what git diff compares. With the files now, those Git does not know yet come too.
	between []string
	now     bool
	// uncommitted: what changed since the last commit, of which some may be staged.
	uncommitted bool
	// apart are the folders that entries left out: repositories of their own, whose files are not the project's.
	apart []string
	// counts is the engine's. Without it a list also keeps what the files hold.
	counts *sync.Map
}

// countedFile is what a list tells of a file that Git does not know, for as long as the file is this old and this large. Of
// those Git keeps no record, and there can be thousands.
type countedFile struct {
	size     int64
	modified time.Time
	mode     os.FileMode
	entry    gitEntry
}

// is tells whether nobody wrote the file since.
func (f countedFile) is(info os.FileInfo) bool {
	return f.size == info.Size() && f.modified.Equal(info.ModTime()) && f.mode == info.Mode()
}

// heldLimit is how many bytes of such files a commit keeps in memory, to bring them back when a hook that is stopped put
// them aside.
const heldLimit = 256 << 20

var commitName = regexp.MustCompile(`^[0-9a-f]{7,64}$`)

func gitDifference(ctx context.Context, repo, kind, name string) (*gitChanges, error) {
	dir, err := fileio.ResolveLinks(repo)
	if err != nil {
		return nil, err
	}
	top, err := gitTop(dir)
	if err != nil {
		return nil, err
	}
	if top == "" {
		return nil, errNoRepository
	}
	switch kind {
	case "work", "staged":
		last, err := lastCommit(ctx, dir)
		if kind == "staged" {
			return &gitChanges{dir: dir, between: []string{"--cached", last}}, err
		}
		return &gitChanges{dir: dir, between: []string{last}, now: true, uncommitted: true}, err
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
	now    state // on the disk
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
	var names []string
	if d.now {
		if list, names, err = d.unlisted(ctx, list, paths); err != nil {
			return nil, err
		}
	}
	for i := range list {
		if err := list[i].read(d.dir); err != nil {
			return nil, err
		}
	}
	if !d.now {
		return list, nil
	}
	added, err := d.looseEntries(ctx, names, len(paths) == 0)
	list = append(list, added...)
	slices.SortStableFunc(list, func(a, b gitEntry) int { return strings.Compare(a.Path, b.Path) })
	return list, err
}

// unlisted adds what git diff leaves out: files in conflict that are as the last commit has them, for which a commit waits all
// the same. It names the files that Git does not know.
func (d *gitChanges) unlisted(ctx context.Context, list []gitEntry, paths []string) (_ []gitEntry, names []string, err error) {
	at := map[string]int{}
	for i, e := range list {
		at[e.Path] = i
	}
	args := []string{"--literal-pathspecs", "ls-files", "-z", "-t", "--others", "--unmerged", "--exclude-standard", "--"}
	out, err := readProjectGit(ctx, d.dir, nil, append(args, paths...)...)
	d.apart = nil
	for line := range strings.SplitSeq(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		if path, ok := strings.CutPrefix(line, "? "); ok {
			if _, known := at[path]; strings.HasSuffix(path, "/") {
				d.apart = append(d.apart, path)
			} else if !known {
				names = append(names, path)
			}
			continue
		}
		head, path, ok := strings.Cut(line, "\t") // once for each side
		if !ok || !d.uncommitted {
			continue
		}
		i, known := at[path]
		if !known {
			i, at[path] = len(list), len(list)
			list = append(list, gitEntry{ChangedFile: ChangedFile{FileCount: snapshot.FileCount{Path: path, Added: new(0), Deleted: new(0)}, Kind: "gone"}})
		}
		list[i].Conflict = true
		// The mode, the blob and which side it is: 2 is the last commit's.
		if side := strings.Split(head, " "); list[i].status == "" && len(side) == 4 && side[3] == "2" {
			list[i].Kind, list[i].mode, list[i].blob = "", [2]string{side[1], side[1]}, [2]string{side[2]}
		}
	}
	return list, names, err
}

// looseEntries reads the files that Git does not know. When these are all of them and nobody asks what they hold, it reads
// only those that changed since the last time.
func (d *gitChanges) looseEntries(ctx context.Context, names []string, all bool) ([]gitEntry, error) {
	list, held := make([]gitEntry, 0, len(names)), 0
	brief := all && d.counts != nil
	var before map[string]countedFile
	if brief {
		if last, ok := d.counts.Load(d.dir); ok {
			before = last.(map[string]countedFile)
		}
	}
	next := map[string]countedFile{}
	for _, path := range names {
		info, err := os.Lstat(diskPath(d.dir, path))
		if was, ok := before[path]; ok && err == nil && was.is(info) {
			list, next[path] = append(list, was.entry), was
			continue
		}
		f, now, readErr := d.loose(ctx, path)
		if readErr != nil {
			return nil, readErr
		}
		if held += len(now.data); brief || held > heldLimit {
			now.data, now.held = nil, false
		}
		e := gitEntry{ChangedFile: f.ChangedFile, loose: true, now: now}
		// One changed just now may change again within the same tick of the clock.
		if list = append(list, e); err == nil && time.Since(info.ModTime()) > 2*time.Second {
			next[path] = countedFile{info.Size(), info.ModTime(), info.Mode(), e}
		}
	}
	if brief {
		d.counts.Store(d.dir, next)
	}
	return list, nil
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
			e.Kind, e.Conflict = map[string]string{"A": "new", "D": "gone"}[e.status], e.status == "U"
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
	e.now, e.Made, e.Sum = s, madeByProgram(s.data), sumOf(sides...)
	return nil
}

// given is a mode or a blob that Git names, which writes zeros for none.
func given(name string) string {
	if strings.Trim(name, "0") == "" {
		return ""
	}
	return name
}

// loose reads a file that Git does not know.
func (d *gitChanges) loose(ctx context.Context, path string) (fileLines, state, error) {
	s, err := diskState(diskPath(d.dir, path))
	if err != nil {
		return fileLines{}, s, err
	}
	f, err := linesOf(ctx, path, "new", "", nil, s.data, !s.held)
	f.Sum = sumOf("", "", s.mode, s.id)
	return f, s, err
}

func (d *gitChanges) files(ctx context.Context) ([]ChangedFile, error) {
	list, err := d.entries(ctx)
	return filesOf(list), err
}

func filesOf(list []gitEntry) []ChangedFile {
	files := make([]ChangedFile, len(list))
	for i, e := range list {
		files[i] = e.ChangedFile
	}
	return files
}

func (d *gitChanges) lines(ctx context.Context, path string) (fileLines, error) {
	list, err := d.entries(ctx, path)
	if err != nil || len(list) != 1 {
		return fileLines{ChangedFile: ChangedFile{FileCount: snapshot.FileCount{Path: path}}}, err
	}
	f, err := d.linesOf(ctx, list[0])
	if err != nil || !d.uncommitted || f.Kind != "" || f.lines == nil {
		return f, err
	}
	index, err := openIndex(d.dir)
	if err != nil {
		return f, err
	}
	staged, err := index.entry(ctx, path)
	if errors.Is(err, errConflict) {
		return f, nil
	}
	if err != nil || staged == (indexEntry{given(list[0].mode[0]), given(list[0].blob[0])}) {
		return f, err
	}
	f.on, err = index.stagedHunks(ctx, f, staged)
	return f, err
}

func (d *gitChanges) linesOf(ctx context.Context, e gitEntry) (fileLines, error) {
	if e.loose {
		f, _, err := d.loose(ctx, e.Path)
		return f, err
	}
	f := fileLines{ChangedFile: e.ChangedFile}
	if f.Kind == "" && e.mode[0] != e.mode[1] {
		f.mode = "old mode " + e.mode[0] + "\nnew mode " + e.mode[1] + "\n"
	}
	if f.Added == nil {
		return f, nil
	}
	// Every line of both sides stands in a patch with that much around each change.
	text, err := d.capped(ctx, 2*readLimit, d.diff([]string{e.Path}, "--unified="+strconv.Itoa(readLimit))...)
	if errors.Is(err, errTooLarge) {
		f.Large, f.Added, f.Deleted = true, nil, nil
		return f, nil
	}
	f.lines = linediff.Read(string(text))
	return f, err
}

func (d *gitChanges) patch(ctx context.Context, path string) (string, error) {
	// git apply takes names from the top of the repository, which the project may be a folder of.
	index, err := openIndex(d.dir)
	if err != nil {
		return "", err
	}
	paths := []string{cmp.Or(path, ".")}
	list, err := d.entries(ctx, paths...)
	if err != nil {
		return "", err
	}
	text, err := readProjectGit(ctx, d.dir, nil, d.diff(paths, "--unified=3", "--no-relative")...)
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
		f, now, err := d.loose(ctx, e.Path)
		if err != nil {
			return "", err
		}
		f.Path = index.name(f.Path)
		out.WriteString(filePatch(f, now.mode))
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

func (d *gitChanges) sides(ctx context.Context, path string) (fileSides, error) {
	list, err := d.entries(ctx, path)
	if err != nil {
		return fileSides{}, err
	}
	if len(list) != 1 {
		return fileSides{}, ErrStale
	}
	e := list[0]
	if e.status == "U" {
		return fileSides{}, errConflict
	}
	s := fileSides{after: e.now, staged: &indexEntry{given(e.mode[0]), given(e.blob[0])}}
	if s.fileLines, err = d.linesOf(ctx, e); err != nil {
		return s, err
	}
	switch s.staged.Mode {
	case "":
		s.before = turnFile{Missing: true}
	case linkMode:
		target, err := d.capped(ctx, sideLimit, "cat-file", "blob", s.staged.Blob)
		s.before = turnFile{Link: string(target)}
		return s, err
	case "160000":
		return s, lang.Errorf("다른 저장소를 담은 폴더는 여기서 되돌릴 수 없습니다")
	default:
		// As a checkout would write it: with the line ends of this computer and through the project's filters.
		data, err := d.capped(ctx, sideLimit, "cat-file", "--filters", d.between[0]+":./"+path)
		s.before = turnFile{Data: data, Mode: filePerm(s.staged.Mode)}
		return s, err
	}
	return s, nil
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
