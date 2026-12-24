package conversation

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/linediff"
	"github.com/almightie0214/igor-theora/core/store"
)

// Discard names a change that a person takes back: a hunk of a file, or all that happened to the file.
type Discard struct {
	Range string `json:"range"`
	Path  string `json:"path"`
	Hunk  *int   `json:"hunk"` // from 0 in the patch of the file
	Sum   string `json:"sum"`  // of the change as the screen showed it
}

var (
	// ErrStale says that the change on the screen is not the one there now.
	ErrStale = lang.Errorf("그사이 파일이 바뀌었습니다. 새로 읽은 것을 보고 다시 누르세요")
	// ErrChangedAgain says that a later change stands on the one to take back.
	ErrChangedAgain = lang.Errorf("그 뒤에 또 바뀌어 되돌리지 않았습니다")
)

// hunkLines is how many lines around a change belong to its hunk, on the screen and here.
const hunkLines = 3

// fileSides is a change of a file with what it takes to take it back.
type fileSides struct {
	fileLines
	before turnFile
	after  state
	// staged is the file in the last commit, for a change that Git compares with it.
	staged *indexEntry
}

// Discard takes a change back and leaves what came after it. What the file held is written down first, and the
// number of that record comes back.
func (e *Engine) Discard(ctx context.Context, id string, d Discard) (int, error) {
	if kind, _, _ := strings.Cut(d.Range, ":"); kind != "all" && kind != "turn" && kind != "work" {
		return 0, lang.Errorf("이 범위의 변경은 되돌릴 수 없습니다")
	}
	c, err := e.Store.Conversation(id)
	if err != nil {
		return 0, err
	}
	compared, err := e.difference(ctx, id, d.Range)
	if err != nil {
		return 0, err
	}
	s, err := compared.sides(ctx, d.Path)
	if err != nil {
		return 0, err
	}
	if s.Sum != d.Sum {
		return 0, ErrStale
	}
	n, err := e.takeBack(ctx, c, s, d.Hunk)
	if err == nil {
		e.changedFiles(ctx, c)
	}
	return n, err
}

// folderOf is where the folder of a conversation really is.
func folderOf(c store.Conversation) string { return cmp.Or(physical(c.Folder), c.Folder) }

func (e *Engine) takeBack(ctx context.Context, c store.Conversation, s fileSides, hunk *int) (int, error) {
	// Half of it would be left if it ended with the request.
	ctx = context.WithoutCancel(ctx)
	folder := folderOf(c)
	e.projects.Lock()
	defer e.projects.Unlock()
	path, err := e.restorablePath(c, s.Path)
	if err != nil {
		return 0, err
	}
	now, err := captureTurnFile(path)
	if err != nil {
		return 0, err
	}
	if s.Kind != "" {
		hunk = nil // The only one there is.
	}
	next, err := s.undone(ctx, path, now, hunk)
	if err != nil {
		return 0, err
	}
	record := undoFile{File: now, Left: contentName(next)}
	index, git, err := e.freeIndex(folder)
	if err == nil && git && filepath.IsLocal(filepath.FromSlash(s.Path)) {
		if s.staged != nil {
			err = index.unstage(ctx, s, hunk, &record)
		} else {
			err = index.follow(ctx, s.Path, now, next, &record)
		}
	}
	if err != nil {
		return 0, err
	}
	n, err := saveUndo(c.Dir, Undo{At: undoTime(), Path: s.Path, Line: s.line(hunk)}, record)
	if err == nil {
		if err = next.restore(path); err != nil {
			err = errors.Join(err, os.Remove(undoPath(c.Dir, n)))
		}
	}
	if err != nil {
		if record.Staged != nil {
			err = errors.Join(err, index.put(ctx, s.Path, *record.Staged))
		}
		return 0, err
	}
	e.dropUndos(ctx, c)
	return n, nil
}

// freeIndex opens what is staged in a folder whose files are about to change. A commit under way refuses: its hooks work on
// them. Without a repository there is neither.
func (e *Engine) freeIndex(folder string) (index projectIndex, git bool, err error) {
	index, err = openIndex(folder)
	if errors.Is(err, errNoRepository) {
		return index, false, nil
	}
	if err == nil {
		err = e.commits.free(index)
	}
	return index, true, err
}

// restorablePath finds the file of a change on the disk and checks that it may be written, as a turn's restore does.
func (e *Engine) restorablePath(c store.Conversation, name string) (string, error) {
	folder := folderOf(c)
	path := diskPath(folder, name)
	if err := makeFolder(folder, name); err != nil {
		return "", err
	}
	return path, e.checkRestore(c, path)
}

// makeFolder makes the folder of a file in the one that holds them all, which may have gone with it. No link leads out here.
func makeFolder(folder, name string) error {
	local := filepath.FromSlash(name)
	if !filepath.IsLocal(local) {
		return nil
	}
	root, err := os.OpenRoot(folder)
	if err != nil {
		return err
	}
	return errors.Join(root.MkdirAll(filepath.Dir(local), 0755), root.Close())
}

// undone is what a file holds without a change, or without one hunk of it. Lines that came later stay.
func (s fileSides) undone(ctx context.Context, path string, now turnFile, hunk *int) (turnFile, error) {
	if hunk == nil {
		// A large file is known by its size and time, and one of a backup by its content.
		disk, err := diskState(path)
		if err != nil {
			return turnFile{}, err
		}
		if disk.holds(s.after) || savedState(now).holds(s.after) {
			f := s.before
			if !now.Missing && gitMode(now.Mode) == gitMode(f.Mode) {
				f.Mode = now.Mode
			}
			return f, nil
		}
	}
	if s.lines == nil || s.Kind == "gone" || now.Missing || now.Link != "" {
		return turnFile{}, ErrChangedAgain
	}
	data, err := s.without(ctx, string(now.Data), hunk)
	return turnFile{Data: data, Mode: now.Mode}, err
}

// without takes the lines of a change out of a text that may have changed since, and puts those before the change in
// their place.
func (s fileSides) without(ctx context.Context, now string, hunk *int) ([]byte, error) {
	var text strings.Builder
	for _, l := range s.lines {
		if l.Kind != '-' {
			text.WriteString(l.Text)
		}
	}
	after, later, end := text.String(), now, ""
	if crlf(after) != crlf(later) {
		// Git reads the file with other line ends than the disk has, or an editor changed them since.
		if end = "\n"; crlf(later) {
			end = "\r\n"
		}
		after, later = strings.ReplaceAll(after, "\r\n", "\n"), strings.ReplaceAll(later, "\r\n", "\n")
	}
	kept, err := linediff.Lines(ctx, []byte(after), []byte(later))
	if err != nil {
		return nil, err
	}
	hunks, err := s.hunks(hunk)
	if err != nil {
		return nil, err
	}
	places, lines := placesOf(kept), slices.Collect(strings.Lines(now))
	for _, r := range slices.Backward(runsOf(s.lines, hunks, '+')) {
		from, err := r.find(places, len(lines))
		if err != nil {
			return nil, err
		}
		old := r.lines
		for i, line := range old {
			if text, ok := strings.CutSuffix(line, "\n"); ok && end != "" {
				old[i] = strings.TrimSuffix(text, "\r") + end
			}
		}
		lines = slices.Replace(lines, from, from+r.to-r.from, old...)
	}
	return []byte(joined(lines, cmp.Or(end, "\n"))), nil
}

// joined makes a text of lines. One that was the last may have no end of its own.
func joined(lines []string, end string) string {
	for i := range len(lines) - 1 {
		if !strings.HasSuffix(lines[i], "\n") {
			lines[i] += end
		}
	}
	return strings.Join(lines, "")
}

func crlf(text string) bool {
	line, _, _ := strings.Cut(text, "\n")
	return strings.HasSuffix(line, "\r")
}

// lineRun is a run of lines of a change: the lines from..to of one side stand in place of others on the other side.
type lineRun struct {
	from, to int
	lines    []string // the others
}

func (r lineRun) same(o lineRun) bool {
	return r.from == o.from && r.to == o.to && slices.Equal(r.lines, o.lines)
}

// runsOf lists the runs of some hunks, by the lines of the side that has the marked ones: '+' after the change, '-' before it.
func runsOf(lines []linediff.Line, hunks [][2]int, side byte) (runs []lineRun) {
	at, open := 0, false
	for i, l := range lines {
		if l.Kind == ' ' {
			at, open = at+1, false
			continue
		}
		if slices.ContainsFunc(hunks, func(h [2]int) bool { return i >= h[0] && i < h[1] }) {
			if !open {
				runs, open = append(runs, lineRun{from: at, to: at}), true
			}
			r := &runs[len(runs)-1]
			if l.Kind == side {
				r.to++
			} else {
				r.lines = append(r.lines, l.Text)
			}
		}
		if l.Kind == side {
			at++
		}
	}
	return runs
}

// hunks gives one hunk of a file, or all.
func (f fileLines) hunks(hunk *int) ([][2]int, error) {
	all := linediff.Hunks(f.lines, hunkLines)
	if hunk == nil {
		return all, nil
	}
	if *hunk < 0 || *hunk >= len(all) {
		return nil, ErrStale
	}
	return all[*hunk : *hunk+1], nil
}

// line tells where a hunk begins to change the file, counted from 1.
func (s fileSides) line(hunk *int) int {
	if hunks, err := s.hunks(hunk); hunk != nil && err == nil {
		if runs := runsOf(s.lines, hunks, '+'); len(runs) > 0 {
			return runs[0].from + 1
		}
	}
	return 0
}

// placesOf tells where each line of a text is in a later one, -1 when it is gone.
func placesOf(kept []linediff.Line) []int {
	var places []int
	n := 0
	for _, l := range kept {
		switch l.Kind {
		case ' ':
			places = append(places, n)
			n++
		case '-':
			places = append(places, -1)
		case '+':
			n++
		}
	}
	return places
}

// find tells where the lines of a run stand now, together and as they were.
func (r lineRun) find(places []int, lines int) (int, error) {
	again := func(i int) error { return lang.Errorf("%d번째 줄은 %w", r.from+i+1, ErrChangedAgain) }
	for i := range r.to - r.from {
		if p := places[r.from+i]; p < 0 || p != places[r.from]+i {
			return 0, again(i)
		}
	}
	if r.to > r.from {
		return places[r.from], nil
	}
	// Lines that went leave a place between two that must still be side by side.
	from, to := 0, lines
	if r.from > 0 {
		from = places[r.from-1] + 1
	}
	if r.from < len(places) {
		to = places[r.from]
	}
	if from != to || r.from > 0 && from == 0 {
		return 0, again(0)
	}
	return from, nil
}

// changedFiles tells the screens of a conversation that a person changed its files here, and the lists what it changed so far.
func (e *Engine) changedFiles(ctx context.Context, c store.Conversation) {
	e.FilesChanged(c.Folder)
	e.left(ctx, c, true)
}
