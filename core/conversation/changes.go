package conversation

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/linediff"
	"github.com/almightie0214/igor-theora/core/snapshot"
	"github.com/almightie0214/igor-theora/core/store"
)

// TurnStart is a turn that changed files: its backup holds the files before its first change.
type TurnStart struct {
	Seq int    `json:"seq"`
	At  string `json:"at"`
}

type backup struct {
	seq   int
	files bool // turns/<seq>.files.json, otherwise a Git snapshot turns/<seq>.json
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
		name, files := strings.CutSuffix(e.Name(), ".files.json")
		if !files {
			var ok bool
			if name, ok = strings.CutSuffix(name, ".json"); !ok {
				continue
			}
		}
		seq, err := strconv.Atoi(name)
		if err != nil || seq < 1 {
			continue
		}
		list = append(list, backup{seq, files})
	}
	slices.SortFunc(list, func(a, b backup) int { return a.seq - b.seq })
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
		out = append(out, TurnStart{b.seq, times[b.seq]})
	}
	return out, nil
}

// ChangedFile is one file of a comparison. Large marks a file over the read limit,
// counted without lines like a binary file.
type ChangedFile struct {
	snapshot.FileCount
	Large bool `json:"large,omitzero"`
}

// Changes compares files over a turn or the whole conversation. Paths are relative
// to the project with forward slashes, or absolute for files written outside it.
type Changes struct {
	From      int           `json:"from"`
	To        int           `json:"to"` // the turn whose start ends the range; 0 = now
	Files     []ChangedFile `json:"files,omitempty"`
	Patch     string        `json:"patch,omitempty"`
	Truncated bool          `json:"truncated"`
}

// readLimit caps what one side of a comparison reads into memory.
const readLimit = 2 << 20

// Changes reads the turn backups only. turn is a turn number or "all" (before the first
// turn → now). A range ends at the next backup of either kind, so a folder that gained
// Git mid-conversation compares across both. With file set it returns that file's patch.
func (e *Engine) Changes(ctx context.Context, id, turn, file string) (Changes, error) {
	var out Changes
	c, err := e.Store.Conversation(id)
	if err != nil {
		return out, err
	}
	list, err := backups(c.Dir)
	if err != nil || len(list) == 0 {
		return out, err
	}
	i, j, err := turnRange(list, turn)
	if err != nil {
		return out, err
	}
	out.From = list[i].seq
	if j < len(list) {
		out.To = list[j].seq
	}
	cmpr, err := e.compare(ctx, c, list, i, j, file)
	if err != nil {
		return out, err
	}
	start, end, err := cmpr.states()
	if err != nil {
		return out, err
	}
	paths := changedPaths(start, end, file)
	contents, err := readContents(ctx, c, paths, start, end)
	if err != nil {
		return out, err
	}
	out.Files = []ChangedFile{}
	for _, p := range paths {
		f, patch, truncated, err := changedFile(ctx, p, start[p], end[p], contents, file != "")
		if err != nil {
			return out, err
		}
		out.Files = append(out.Files, f)
		out.Patch, out.Truncated = patch, truncated
	}
	if file != "" {
		out.Files = nil
	}
	return out, nil
}

// turnRange gives the backups [i, j) that one turn or the whole conversation spans.
func turnRange(list []backup, turn string) (i, j int, err error) {
	if turn == "all" {
		return 0, len(list), nil
	}
	seq, err := strconv.Atoi(turn)
	i = slices.IndexFunc(list, func(b backup) bool { return b.seq == seq })
	if err != nil || i < 0 {
		return 0, 0, os.ErrNotExist
	}
	return i, i + 1, nil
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
// from disk, stored blobs in one Git process. Nothing over readLimit is read.
func readContents(ctx context.Context, c store.Conversation, paths []string, start, end map[string]state) (map[string]snapshot.Blob, error) {
	var ids []string
	disk := map[string]string{}
	for _, p := range paths {
		for _, s := range []state{start[p], end[p]} {
			switch {
			case s.missing || s.held || s.size > readLimit || s.mode == "other":
			case s.disk != "":
				disk[s.id] = s.disk
			default:
				ids = append(ids, s.id)
			}
		}
	}
	blobs, err := snapshot.ReadBlobs(ctx, filepath.Join(c.Dir, "turns.git"), ids, readLimit)
	if err != nil {
		return nil, err
	}
	for id, path := range disk {
		if blobs[id], err = readCapped(path); err != nil {
			return nil, err
		}
	}
	return blobs, ctx.Err()
}

func content(s state, blobs map[string]snapshot.Blob) (data []byte, large bool) {
	switch {
	case s.missing:
		return nil, false
	case s.held:
		return s.data, s.size > readLimit
	}
	b := blobs[s.id]
	return b.Data, s.size > readLimit || b.Size > readLimit || s.mode == "other"
}

// changedFile counts one file's lines, and with patch set writes its hunks. A mode
// change is shown the way Git shows it, ahead of the hunks.
func changedFile(ctx context.Context, p string, before, after state, blobs map[string]snapshot.Blob, patch bool) (ChangedFile, string, bool, error) {
	f := ChangedFile{FileCount: snapshot.FileCount{Path: p}}
	a, largeA := content(before, blobs)
	b, largeB := content(after, blobs)
	header := ""
	if !before.missing && !after.missing && before.mode != after.mode {
		header = "old mode " + before.mode + "\nnew mode " + after.mode + "\n"
	}
	if f.Large = largeA || largeB; f.Large || linediff.Binary(a) || linediff.Binary(b) {
		return f, header, false, nil
	}
	c, err := linediff.Diff(ctx, a, b, patch)
	f.Added, f.Deleted = &c.Added, &c.Deleted
	return f, header + c.Patch, c.Truncated, err
}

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
