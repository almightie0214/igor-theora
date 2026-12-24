package conversation

import (
	"bytes"
	"cmp"
	"context"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/linediff"
)

// indexEntry is a file as Git keeps it, in a commit or staged for the next. It is empty when the file is not there.
type indexEntry struct {
	Mode string `json:"mode,omitempty"`
	Blob string `json:"blob,omitempty"`
}

// projectIndex is what is staged in a project. Git names its files from the top of the repository, which the project
// may be a folder of.
type projectIndex struct{ top, prefix string }

const submoduleMode = "160000"

func openIndex(project string) (projectIndex, error) {
	top, err := gitTop(project)
	if err != nil {
		return projectIndex{}, err
	}
	if top == "" {
		return projectIndex{}, errNoRepository
	}
	prefix, err := filepath.Rel(top, project)
	return projectIndex{top, filepath.ToSlash(prefix)}, err
}

func (x projectIndex) name(file string) string { return path.Join(x.prefix, file) }

// git changes what is staged, also when the one who asked no longer waits: Git that is ended in the middle leaves its lock,
// which keeps out every other Git until someone deletes it.
func (x projectIndex) git(ctx context.Context, input *bytes.Buffer, args ...string) ([]byte, error) {
	return projectGit(context.WithoutCancel(ctx), x.top, input, append([]string{"--literal-pathspecs"}, args...)...)
}

// entry reads what is staged of a file.
func (x projectIndex) entry(ctx context.Context, file string) (indexEntry, error) {
	out, err := readProjectGit(ctx, x.top, nil, "--literal-pathspecs", "ls-files", "--stage", "-z", "--", x.name(file))
	head, _, ok := strings.Cut(string(out), "\t")
	if err != nil || !ok {
		return indexEntry{}, err
	}
	parts := strings.Split(head, " ") // the mode, the blob and which side of a conflict it is
	if len(parts) != 3 || parts[2] != "0" {
		return indexEntry{}, errConflict
	}
	return indexEntry{parts[0], parts[1]}, nil
}

var (
	errConflict     = lang.Errorf("충돌이 남은 파일입니다. 충돌을 먼저 푸세요")
	errMixed        = lang.Errorf("이 변경이 스테이지에 다른 변경과 섞여 올라 있어 되돌리지 않았습니다. 먼저 스테이지에서 내리세요")
	errNoRepository = lang.Errorf("Git 저장소가 아닙니다")
)

// put stages a file as an entry tells it.
func (x projectIndex) put(ctx context.Context, file string, e indexEntry) error {
	if e == (indexEntry{}) {
		_, err := x.git(ctx, nil, "update-index", "--force-remove", "--", x.name(file))
		return err
	}
	_, err := x.git(ctx, bytes.NewBufferString(e.Mode+" "+e.Blob+"\t"+x.name(file)+"\x00"), "update-index", "-z", "--index-info")
	return err
}

// putHunk stages one hunk of a change since the last commit, or takes it out. What was staged of its lines before gives way.
func (x projectIndex) putHunk(ctx context.Context, f fileLines, last indexEntry, hunk int, on bool) error {
	staged, err := x.entry(ctx, f.Path)
	if err != nil {
		return err
	}
	text, err := x.withHunk(ctx, f, staged, hunk, on)
	if err != nil {
		return err
	}
	blob, err := x.git(ctx, bytes.NewBufferString(text), "hash-object", "-w", "--stdin")
	if err != nil {
		return err
	}
	return x.put(ctx, f.Path, indexEntry{cmp.Or(staged.Mode, last.Mode), strings.TrimSpace(string(blob))})
}

// stagedRuns tells what is staged of a file, by the lines of the last commit.
func (x projectIndex) stagedRuns(ctx context.Context, f fileLines, staged indexEntry) (last []string, runs []lineRun, err error) {
	for _, l := range f.lines {
		if l.Kind != '+' {
			last = append(last, l.Text)
		}
	}
	var text []byte
	if staged.Blob != "" {
		if text, err = readProjectGit(ctx, x.top, nil, "cat-file", "blob", staged.Blob); err != nil {
			return nil, nil, err
		}
	}
	lines, err := linediff.Lines(ctx, []byte(strings.Join(last, "")), text)
	return last, runsOf(lines, [][2]int{{0, len(lines)}}, '-'), err
}

func (x projectIndex) withHunk(ctx context.Context, f fileLines, staged indexEntry, hunk int, on bool) (string, error) {
	hunks, err := f.hunks(&hunk)
	if err != nil {
		return "", err
	}
	lines, runs, err := x.stagedRuns(ctx, f, staged)
	if err != nil {
		return "", err
	}
	mine := runsOf(f.lines, hunks, '-')
	runs = slices.DeleteFunc(runs, func(r lineRun) bool { return touches(mine, r) })
	if on {
		runs = append(runs, mine...)
	}
	slices.SortFunc(runs, func(a, b lineRun) int { return b.from - a.from })
	return replaced(lines, runs), nil
}

// replaced puts the lines of runs, the last of them first, in place of those they stand for.
func replaced(lines []string, runs []lineRun) string {
	for _, r := range runs {
		lines = slices.Replace(lines, r.from, r.to, r.lines...)
	}
	return joined(lines, "\n")
}

// touches tells whether a run lies where a hunk does, or next to it.
func touches(hunk []lineRun, r lineRun) bool {
	return len(hunk) > 0 && r.from <= hunk[len(hunk)-1].to && r.to >= hunk[0].from
}

// stagedHunks tells which hunks of a change since the last commit are staged as they are now.
func (x projectIndex) stagedHunks(ctx context.Context, f fileLines, staged indexEntry) ([]int, error) {
	_, runs, err := x.stagedRuns(ctx, f, staged)
	if err != nil {
		return nil, err
	}
	var on []int
	for i, hunk := range linediff.Hunks(f.lines, hunkLines) {
		mine := runsOf(f.lines, [][2]int{hunk}, '-')
		there := slices.DeleteFunc(slices.Clone(runs), func(r lineRun) bool { return !touches(mine, r) })
		if slices.EqualFunc(mine, there, lineRun.same) {
			on = append(on, i)
		}
	}
	return on, nil
}

// unstage takes a change that a person discards out of what is staged too: the next commit would bring it back.
// The record tells what was there.
func (x projectIndex) unstage(ctx context.Context, s fileSides, hunk *int, record *undoFile) error {
	staged, err := x.entry(ctx, s.Path)
	if err != nil || staged == *s.staged {
		return err
	}
	if hunk == nil {
		if err := x.put(ctx, s.Path, *s.staged); err != nil {
			return err
		}
		record.Staged, record.LeftStaged = &staged, *s.staged
		return nil
	}
	if err := x.putHunk(ctx, s.fileLines, *s.staged, *hunk, false); err != nil {
		return err
	}
	record.Staged = &staged
	record.LeftStaged, err = x.entry(ctx, s.Path)
	return err
}

// restage puts back what unstage took out, unless something else was staged since.
func (x projectIndex) restage(ctx context.Context, file string, record undoFile) error {
	now, err := x.entry(ctx, file)
	if err != nil || now != record.LeftStaged {
		return err
	}
	if blob := record.Staged.Blob; blob != "" {
		// Git throws away what nothing names after a while.
		if _, err := readProjectGit(ctx, x.top, nil, "cat-file", "-e", blob); err != nil {
			return nil
		}
	}
	return x.put(ctx, file, *record.Staged)
}

// held reads what is staged, or as in the last commit, of files that a restore changes, and of those that a copy tells of.
// One with a conflict is left out: nothing of it is committed before the person settles it.
func (x projectIndex) held(ctx context.Context, changed []ChangedFile, back *undoTurn) (map[string]indexEntry, error) {
	files := map[string]indexEntry{}
	for _, f := range changed {
		files[x.name(f.Path)] = indexEntry{}
	}
	if back != nil && back.Top == x.repository() {
		for name := range back.Index {
			files[name] = indexEntry{}
		}
	}
	out, err := readProjectGit(ctx, x.top, nil, "ls-files", "--stage", "-z")
	for line := range strings.SplitSeq(string(out), "\x00") {
		head, name, _ := strings.Cut(line, "\t")
		if _, asked := files[name]; !asked {
			continue
		}
		if parts := strings.Split(head, " "); len(parts) == 3 && parts[2] == "0" {
			files[name] = indexEntry{parts[0], parts[1]}
		} else {
			delete(files, name)
		}
	}
	return files, err
}

// holdAgain puts entries back as held read them.
func (x projectIndex) holdAgain(ctx context.Context, files map[string]indexEntry) error {
	// Git throws away what nothing names after a while.
	var ids, gone, there bytes.Buffer
	for _, f := range files {
		if f.Blob != "" && f.Mode != submoduleMode {
			ids.WriteString(f.Blob + "\n")
		}
	}
	known, err := readProjectGit(ctx, x.top, &ids, "cat-file", "--batch-check")
	if err != nil {
		return err
	}
	lost := map[string]bool{}
	for line := range strings.Lines(string(known)) {
		if id, ok := strings.CutSuffix(strings.TrimSpace(line), " missing"); ok {
			lost[id] = true
		}
	}
	for name, f := range files {
		if f.Blob == "" {
			gone.WriteString(name + "\x00")
		} else if !lost[f.Blob] {
			there.WriteString(f.Mode + " " + f.Blob + "\t" + name + "\x00")
		}
	}
	if _, err = x.git(ctx, &gone, "update-index", "--force-remove", "-z", "--stdin"); err == nil {
		_, err = x.git(ctx, &there, "update-index", "--replace", "-z", "--index-info")
	}
	return err
}
