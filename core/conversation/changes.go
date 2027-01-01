package conversation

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

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/linediff"
	"github.com/almightie0214/igor-theora/core/snapshot"
	"github.com/almightie0214/igor-theora/core/store"
)

// TurnStart is a turn that changed files: its backup holds the files before its first change.
type TurnStart struct {
	Seq int    `json:"seq"`
	At  string `json:"at"`
}

// backup is what a project held at one point: before the first change of a turn, or right before all of it was put back,
// which a copy keeps. A Git snapshot speaks for every file of the project, and one of files for those alone that change.
type backup struct {
	name  string // the number of the turn, or u and that of the copy
	seq   int    // of the turn; 0 for a copy
	files bool   // turns/<name>.files.json, otherwise a Git snapshot turns/<name>.json
	// outside is for turns/<name>.outside.json, which has files too: those that the other backup of the turn does not hold.
	outside bool
}

func (b backup) path(dir string) string {
	switch {
	case b.outside:
		return outsidePath(dir, b.name)
	case b.files:
		return fileTurnPath(dir, b.name)
	}
	return turnPath(dir, b.name)
}

// backupOf reads what the name of a file says that holds one.
func backupOf(file string) (b backup, ok bool) {
	if b.name, b.outside = strings.CutSuffix(file, ".outside.json"); b.outside {
		b.files = true
	} else if b.name, b.files = strings.CutSuffix(file, ".files.json"); !b.files {
		if b.name, ok = strings.CutSuffix(file, ".json"); !ok {
			return b, false
		}
	}
	b.seq, _ = strconv.Atoi(b.name)
	return b, true
}

func backups(dir string) ([]backup, error) {
	entries, err := os.ReadDir(filepath.Join(dir, "turns.git", "turns"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var list []backup
	for _, e := range entries {
		if b, ok := backupOf(e.Name()); ok && b.seq > 0 {
			list = append(list, b)
		}
	}
	slices.SortStableFunc(list, func(a, b backup) int { return a.seq - b.seq })
	return list, nil
}

func turnStarts(dir string, words []store.HumanWordOutline) ([]TurnStart, error) {
	list, err := backups(dir)
	if err != nil || len(list) == 0 {
		return []TurnStart{}, err
	}
	times := make(map[int]string, len(words))
	for _, w := range words {
		times[w.Seq] = w.RecordedAt
	}
	out := make([]TurnStart, 0, len(list))
	for _, b := range list {
		if at, ok := times[b.seq]; ok { // The person did not go back over it.
			out = append(out, TurnStart{b.seq, at})
			delete(times, b.seq) // It may have two.
		}
	}
	return out, nil
}

// ChangedFile is one file of a comparison. Large marks a file over the read limit,
// counted without lines like a binary file. Its path is relative to the project with
// forward slashes, or absolute for one written outside it.
type ChangedFile struct {
	snapshot.FileCount
	Large   bool   `json:"large,omitzero"`
	Kind    string `json:"kind,omitempty"`   // "new" or "gone"
	Picture bool   `json:"picture,omitzero"` // the screen can show both sides
	Made    bool   `json:"made,omitzero"`    // it says that a program wrote it
	// Conflict says that Git takes no commit before the file is staged as it shall be.
	Conflict bool `json:"conflict,omitzero"`
	// Sum names what both sides hold. It is another one as soon as either changes.
	Sum string `json:"sum"`
	// Staged is what of it the next commit holds, among those that are not committed.
	Staged *FileStage `json:"staged,omitempty"`
}

// sumOf names both sides of a change by their modes and Git blobs, so that ranges with the same change agree.
func sumOf(sides ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(sides, "\n")))
	return hex.EncodeToString(sum[:8])
}

// madeByProgram finds what the tools that write code leave in its first lines.
func madeByProgram(data []byte) bool {
	lines := bytes.SplitN(data[:min(len(data), 1<<10)], []byte("\n"), 6)
	return slices.ContainsFunc(lines[:min(len(lines), 5)], func(line []byte) bool { return bytes.Contains(line, []byte("Code generated")) })
}

// FileChange is what happened to one file.
type FileChange struct {
	ChangedFile
	// Patch is its hunks, or all of it as one, with the change of its mode the way Git writes it ahead of them.
	Patch     string `json:"patch"`
	Truncated bool   `json:"truncated,omitzero"`
	Total     int    `json:"total"` // the lines of the file after the change, or of one that is gone before it
	// Hunks tells which of them the next commit holds as they are, in a file that it holds in part.
	Hunks []int `json:"hunks,omitempty"`
}

// fileLines is a file of a comparison with every line of both sides.
type fileLines struct {
	ChangedFile
	mode  string // the change of its mode, as Git writes it
	lines []linediff.Line
	on    []int // the hunks that are staged
}

// difference compares two points of a project: turn backups, or what its Git knows.
type difference interface {
	files(ctx context.Context) ([]ChangedFile, error)
	// lines reads one file. One that did not change has none.
	lines(ctx context.Context, path string) (fileLines, error)
	// patch writes what git apply takes: of one file, or of all that fit in one.
	patch(ctx context.Context, path string) (string, error)
	// side reads a file before or after the change.
	side(ctx context.Context, path string, after bool) ([]byte, error)
	// sides reads what it takes to take the change of a file back.
	sides(ctx context.Context, path string) (fileSides, error)
}

const (
	readLimit = 2 << 20 // of the lines of one side of a comparison
	sideLimit = MaxAttachment
)

var errTooLarge = lang.Errorf("파일이 너무 큼")

// difference reads the name of two points that the change view compares:
//
//	all             the start of the first turn and now
//	turn:<number>   the start of a turn and of the next one
//	since:<number>  now and the start of a turn, as going back to it would change the files
//	undo:<number>   now and a copy of what the files held, as bringing that back would change them
//	work, staged    the last commit and the files now, or what is staged
//	commit:<id>     a commit and the one before it
//	base:<branch>   where the branch in use left another, and the files now
func (e *Engine) difference(ctx context.Context, id, between string) (difference, error) {
	c, err := e.Store.Conversation(id)
	if err != nil {
		return nil, err
	}
	kind, name, _ := strings.Cut(between, ":")
	switch kind {
	case "all", "turn", "since":
		return e.turnDifference(c, kind, name)
	case "undo":
		n, _ := strconv.Atoi(name)
		list, err := backupsNamed(c.Dir, copyName(n))
		if err != nil {
			return nil, err
		}
		return e.goingBack(c, list)
	}
	d, err := gitDifference(ctx, c.Folder, kind, name)
	if err != nil {
		return nil, err
	}
	d.counts = &e.counts
	return d, nil
}

// Changes lists the files that differ between two points.
func (e *Engine) Changes(ctx context.Context, id, between string) ([]ChangedFile, error) {
	d, err := e.difference(ctx, id, between)
	if err != nil {
		return nil, err
	}
	return d.files(ctx)
}

// FileChange reads what happened to one file, with all of it when whole is set.
func (e *Engine) FileChange(ctx context.Context, id, between, path string, whole bool) (FileChange, error) {
	var out FileChange
	d, err := e.difference(ctx, id, between)
	if err != nil {
		return out, err
	}
	f, err := d.lines(ctx, path)
	if err != nil {
		return out, err
	}
	around, limit := 3, linediff.PatchLimit
	if whole {
		around, limit = len(f.lines), 0
	}
	out.ChangedFile = f.ChangedFile
	out.Hunks = f.on
	out.Patch, out.Truncated = linediff.Write(f.lines, around, limit)
	out.Patch = f.mode + out.Patch
	count := linediff.Count(f.lines)
	if out.Total = len(f.lines) - count.Deleted; f.Kind == "gone" {
		out.Total = count.Deleted
	}
	return out, nil
}

// inPatch tells whether a patch can hold a file: a binary or large one, or one outside the project, it cannot.
func inPatch(f ChangedFile) bool {
	return f.Added != nil && filepath.IsLocal(filepath.FromSlash(f.Path))
}

// Patch writes the change of one file, or of all of them, for git apply. Left counts the files that are not in it.
func (e *Engine) Patch(ctx context.Context, id, between, path string) (patch string, left int, err error) {
	d, err := e.difference(ctx, id, between)
	if err != nil {
		return "", 0, err
	}
	files, err := d.files(ctx)
	if err != nil {
		return "", 0, err
	}
	for _, f := range files {
		if (path == "" || f.Path == path) && !inPatch(f) {
			left++
		}
	}
	patch, err = d.patch(ctx, path)
	return patch, left, err
}

// Side reads a file as it was before or after a change.
func (e *Engine) Side(ctx context.Context, id, between, path string, after bool) ([]byte, error) {
	d, err := e.difference(ctx, id, between)
	if err != nil {
		return nil, err
	}
	return d.side(ctx, path, after)
}

// turnChanges compares the turn backups [i, j) with those after them, and the files now where there are none.
// A range ends at the next backup of either kind, so a folder that gained Git mid-conversation compares across both.
type turnChanges struct {
	e    *Engine
	c    store.Conversation
	list []backup
	i, j int
	back bool // from the end to the start
	// outside are the folders that a comparison of the whole project left out.
	outside []string
}

func (e *Engine) turnDifference(c store.Conversation, kind, name string) (difference, error) {
	list, err := backups(c.Dir)
	if err != nil {
		return nil, err
	}
	d := &turnChanges{e: e, c: c, list: list, j: len(list)}
	if kind != "all" {
		seq, err := strconv.Atoi(name)
		if err == nil && kind == "since" {
			if list, err = e.backTo(c, seq); err != nil {
				return nil, err
			}
			return e.goingBack(c, list)
		}
		d.i = slices.IndexFunc(list, func(b backup) bool { return b.seq == seq })
		if err != nil || d.i < 0 {
			return nil, os.ErrNotExist
		}
		if d.j = slices.IndexFunc(list, func(b backup) bool { return b.seq > seq }); d.j < 0 {
			d.j = len(list)
		}
	}
	return d, nil
}

// goingBack compares the files now with what backups would put back.
func (e *Engine) goingBack(c store.Conversation, to []backup) (*turnChanges, error) {
	if len(to) == 0 {
		return nil, os.ErrNotExist
	}
	return &turnChanges{e: e, c: c, list: to, j: len(to), back: true}, nil
}

// read compares one file, or all of them, and gives those that differ with what each side holds.
func (d *turnChanges) read(ctx context.Context, path string, limit int64) (paths []string, start, end map[string]state, held map[string]snapshot.Blob, err error) {
	if len(d.list) == 0 {
		return nil, nil, nil, nil, nil
	}
	cmpr, err := d.e.compare(ctx, d.c, d.list, d.i, d.j, path, d.back)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	if cmpr.now != nil {
		d.outside = cmpr.now.turn.Excludes
	}
	if start, end, err = cmpr.states(); err != nil {
		return nil, nil, nil, nil, err
	}
	if d.back {
		start, end = end, start
	}
	paths = changedPaths(start, end, path)
	held, err = readContents(ctx, d.c, paths, start, end, limit)
	return paths, start, end, held, err
}

func (d *turnChanges) files(ctx context.Context) ([]ChangedFile, error) {
	paths, start, end, held, err := d.read(ctx, "", readLimit)
	files := make([]ChangedFile, 0, len(paths))
	for _, p := range paths {
		if err != nil {
			break
		}
		var f fileLines
		f, err = changedFile(ctx, p, start[p], end[p], held)
		files = append(files, f.ChangedFile)
	}
	return files, err
}

func (d *turnChanges) lines(ctx context.Context, path string) (fileLines, error) {
	paths, start, end, held, err := d.read(ctx, path, readLimit)
	if err != nil || len(paths) == 0 {
		return fileLines{ChangedFile: ChangedFile{FileCount: snapshot.FileCount{Path: path}}}, err
	}
	return changedFile(ctx, path, start[path], end[path], held)
}

func (d *turnChanges) patch(ctx context.Context, path string) (string, error) {
	paths, start, end, held, err := d.read(ctx, path, readLimit)
	var out strings.Builder
	for _, p := range paths {
		if err != nil {
			break
		}
		var f fileLines
		f, err = changedFile(ctx, p, start[p], end[p], held)
		mode := end[p].mode
		if f.Kind == "gone" {
			mode = start[p].mode
		}
		if inPatch(f.ChangedFile) {
			out.WriteString(filePatch(f, mode))
		}
	}
	return out.String(), err
}

func (d *turnChanges) side(ctx context.Context, path string, after bool) ([]byte, error) {
	paths, start, end, held, err := d.read(ctx, path, sideLimit)
	if err != nil {
		return nil, err
	}
	s := start[path]
	if after {
		s = end[path]
	}
	if len(paths) == 0 || s.missing {
		return nil, os.ErrNotExist
	}
	data, large := content(s, held, sideLimit)
	if large {
		return nil, errTooLarge
	}
	return data, nil
}

func (d *turnChanges) sides(ctx context.Context, path string) (fileSides, error) {
	paths, start, end, held, err := d.read(ctx, path, sideLimit)
	if err != nil {
		return fileSides{}, err
	}
	if len(paths) == 0 {
		return fileSides{}, ErrStale
	}
	f, err := changedFile(ctx, path, start[path], end[path], held)
	if err != nil {
		return fileSides{}, err
	}
	before, err := fileOf(start[path], held)
	return fileSides{fileLines: f, before: before, after: end[path]}, err
}

// fileOf gives what a state holds as a file to write.
func fileOf(s state, held map[string]snapshot.Blob) (turnFile, error) {
	data, large := content(s, held, sideLimit)
	switch {
	case s.missing:
		return turnFile{Missing: true}, nil
	case large:
		return turnFile{}, errTooLarge
	case s.mode == linkMode:
		return turnFile{Link: string(data)}, nil
	}
	return turnFile{Data: data, Mode: filePerm(s.mode)}, nil
}

func filePerm(mode string) os.FileMode {
	if mode == "100755" {
		return 0755
	}
	return 0644
}

// filePatch writes the change of a file that git apply takes. mode is that of the file, before it is gone.
func filePatch(f fileLines, mode string) string {
	before, after, head := "a/"+f.Path, "b/"+f.Path, f.mode
	switch f.Kind {
	case "new":
		before, head = "/dev/null", "new file mode "+mode+"\n"
	case "gone":
		after, head = "/dev/null", "deleted file mode "+mode+"\n"
	}
	out := "diff --git a/" + f.Path + " b/" + f.Path + "\n" + head
	hunks, _ := linediff.Write(f.lines, 3, 0)
	if hunks == "" {
		return out
	}
	// A tab ends a name with a space in it.
	return out + "--- " + before + "\t\n+++ " + after + "\t\n" + hunks
}

func changedPaths(start, end map[string]state, file string) []string {
	var paths []string
	for p, s := range start {
		if !s.same(end[p]) && (file == "" || p == file) {
			paths = append(paths, p)
		}
	}
	slices.Sort(paths)
	return paths
}

// readContents loads the side of each changed file that is not held: work tree files
// from disk, stored blobs in one Git process. Nothing over the limit is read.
func readContents(ctx context.Context, c store.Conversation, paths []string, start, end map[string]state, limit int64) (map[string]snapshot.Blob, error) {
	var ids []string
	disk := map[string]string{}
	for _, p := range paths {
		for _, s := range []state{start[p], end[p]} {
			switch {
			case s.missing || s.held || s.size > limit || s.mode == "other":
			case s.disk != "":
				disk[s.id] = s.disk
			default:
				ids = append(ids, s.id)
			}
		}
	}
	blobs, err := snapshot.ReadBlobs(ctx, filepath.Join(c.Dir, "turns.git"), ids, limit)
	if err != nil {
		return nil, err
	}
	for id, path := range disk {
		if blobs[id], err = readCapped(path, limit); err != nil {
			return nil, err
		}
	}
	return blobs, ctx.Err()
}

func content(s state, blobs map[string]snapshot.Blob, limit int64) (data []byte, large bool) {
	switch {
	case s.missing:
		return nil, false
	case s.held:
		return s.data, s.size > limit
	}
	b := blobs[s.id]
	return b.Data, s.size > limit || b.Size > limit || s.mode == "other"
}

// changedFile reads the lines of both sides of a file. A change of its mode is told the way Git writes it.
func changedFile(ctx context.Context, p string, before, after state, blobs map[string]snapshot.Blob) (fileLines, error) {
	a, largeA := content(before, blobs, readLimit)
	b, largeB := content(after, blobs, readLimit)
	kind, mode := "", ""
	switch {
	case before.missing:
		kind = "new"
	case after.missing:
		kind = "gone"
	case before.mode != after.mode:
		mode = "old mode " + before.mode + "\nnew mode " + after.mode + "\n"
	}
	f, err := linesOf(ctx, p, kind, mode, a, b, largeA || largeB)
	f.Sum = sumOf(before.mode, before.id, after.mode, after.id)
	return f, err
}

func linesOf(ctx context.Context, p, kind, mode string, before, after []byte, large bool) (fileLines, error) {
	f := fileLines{ChangedFile: ChangedFile{FileCount: snapshot.FileCount{Path: p}, Large: large, Kind: kind, Picture: isPicture(p), Made: madeByProgram(after)}, mode: mode}
	if large || linediff.Binary(before) || linediff.Binary(after) {
		return f, nil
	}
	lines, err := linediff.Lines(ctx, before, after)
	count := linediff.Count(lines)
	f.lines, f.Added, f.Deleted = lines, &count.Added, &count.Deleted
	return f, err
}

func isPicture(path string) bool { return strings.HasPrefix(ShownType(path), "image/") }

func displayPath(project, path string) string {
	for _, root := range []string{project, cmp.Or(physical(project), project)} {
		if rel, err := filepath.Rel(root, path); err == nil && filepath.IsLocal(rel) {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(path)
}

func physical(path string) string {
	p, _ := filepath.EvalSymlinks(path)
	return p
}
