package conversation

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"syscall"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/snapshot"
	"github.com/almightie0214/igor-theora/core/store"
)

// state is one file at one point. id is its Git blob ID and identifies the content.
// The content is held in data (held, possibly empty), read from disk, or read from
// the turn store by id. size is -1 until known.
type state struct {
	missing  bool
	mode, id string
	size     int64
	held     bool
	data     []byte
	disk     string
}

// holds tells whether two states hold the same, however the file may be used.
func (s state) holds(o state) bool {
	return s.missing == o.missing && s.id == o.id && (s.mode == linkMode) == (o.mode == linkMode)
}

const linkMode = "120000"

func (s state) same(o state) bool { return s.missing == o.missing && s.mode == o.mode && s.id == o.id }

func heldState(mode string, data []byte) state {
	return state{mode: mode, id: blobID(data), size: int64(len(data)), held: true, data: data}
}

func blobID(data []byte) string {
	h := sha1.New()
	fmt.Fprintf(h, "blob %d\x00", len(data))
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}

func gitMode(perm os.FileMode) string {
	if perm&0100 != 0 {
		return "100755"
	}
	return "100644"
}

func savedState(f turnFile) state {
	switch {
	case f.Missing:
		return state{missing: true}
	case f.Link != "":
		return heldState(linkMode, []byte(f.Link))
	case f.Blob != "" && f.Mode&os.ModeSymlink != 0:
		return state{mode: linkMode, id: f.Blob, size: -1}
	case f.Blob != "":
		return state{mode: gitMode(f.Mode), id: f.Blob, size: -1}
	}
	return heldState(gitMode(f.Mode), f.Data)
}

// source is what one backup knows: a plain-folder backup the files its turn changed,
// a Git backup every project file outside its excluded folders.
type source struct {
	files map[string]state // by display path
	git   bool
	turn  snapshot.Turn
}

// lookup gives the state a source records for path p, and whether it speaks for p.
func (s source) lookup(p string) (state, bool) {
	st, ok := s.files[p]
	if !ok && s.git && snapshot.Covers(s.turn.Excludes, p) {
		return state{missing: true}, true
	}
	return st, ok
}

func loadSource(ctx context.Context, c store.Conversation, b backup) (source, error) {
	s := source{files: map[string]state{}, git: !b.files}
	if b.files {
		saved := map[string]turnFile{}
		_, err := fileio.ReadJSON(b.path(c.Dir), &saved, false)
		s.takes(c, saved)
		return s, err
	}
	if _, err := fileio.ReadJSON(b.path(c.Dir), &s.turn, false); err != nil {
		return s, err
	}
	listed, err := snapshot.SavedFiles(ctx, filepath.Join(c.Dir, "turns.git"), s.turn.Tree)
	for p, f := range listed {
		s.files[p] = state{mode: f.Mode, id: f.ID, size: -1}
	}
	return s, err
}

func (s source) takes(c store.Conversation, saved map[string]turnFile) {
	for path, f := range saved {
		s.files[displayPath(c.Folder, path)] = savedState(f)
	}
}

// comparison holds the sources of one range: [i, j) give each file's start, the
// sources from j on and then the work tree or disk its end.
type comparison struct {
	c          store.Conversation
	start, end []source
	// now is the work tree as a Git backup would record it, when the range starts
	// with one and no later Git backup ends it.
	now *source
}

// compare reads the range [i, j) of some backups, back when the files are to go back to its start.
func (e *Engine) compare(ctx context.Context, c store.Conversation, list []backup, i, j int, file string, back bool) (*comparison, error) {
	cmpr := &comparison{c: c}
	first, err := cmpr.loadStart(ctx, list[i:j], back)
	if err == nil {
		err = cmpr.loadEnd(ctx, list[j:], first != nil)
	}
	if err != nil || first == nil || slices.ContainsFunc(cmpr.end, func(s source) bool { return s.git }) {
		return cmpr, err
	}
	return cmpr, e.scanNow(ctx, cmpr, *first, file)
}

// loadStart reads the range's backups and returns its first Git backup, if any. Later
// Git backups add nothing to the start: the first one already speaks for every file. Of the files outside only those go
// back that nobody else changed since, and no further than that.
func (cmpr *comparison) loadStart(ctx context.Context, list []backup, back bool) (*source, error) {
	first := -1
	if back {
		own, _, err := ownOutside(cmpr.c.Dir, list)
		if err != nil {
			return nil, err
		}
		s := source{files: map[string]state{}}
		s.takes(cmpr.c, own)
		cmpr.start = append(cmpr.start, s)
	}
	for _, b := range list {
		if !b.files && first >= 0 || back && b.outside {
			continue
		}
		s, err := loadSource(ctx, cmpr.c, b)
		if err != nil {
			return nil, err
		}
		if s.git {
			first = len(cmpr.start)
		}
		cmpr.start = append(cmpr.start, s)
	}
	if first < 0 {
		return nil, nil
	}
	return &cmpr.start[first], nil
}

// loadEnd reads the backups after the range up to the first Git backup, which speaks
// for every project file; without a Git start it stops once each listed file has an end.
// What the turns after that found outside the project no Git backup tells.
func (cmpr *comparison) loadEnd(ctx context.Context, list []backup, git bool) error {
	whole := false
	for _, b := range list {
		if !b.outside && (whole || !git && b.files && cmpr.resolved()) {
			continue
		}
		s, err := loadSource(ctx, cmpr.c, b)
		if err != nil {
			return err
		}
		cmpr.end = append(cmpr.end, s)
		whole = whole || s.git
	}
	return nil
}

// resolved reports that every file the start sources list has an end source.
func (cmpr *comparison) resolved() bool {
	for _, s := range cmpr.start {
		for p := range s.files {
			if !slices.ContainsFunc(cmpr.end, func(e source) bool { _, ok := e.files[p]; return ok }) {
				return false
			}
		}
	}
	return true
}

// scanNow lists the work tree for the end of a Git range, with the start backup's
// exclusions. One file's patch reads only that file: the list it came from already
// showed that Git keeps it.
func (e *Engine) scanNow(ctx context.Context, cmpr *comparison, start source, file string) error {
	excludes := start.turn.Excludes
	cmpr.now = &source{files: map[string]state{}, git: true, turn: snapshot.Turn{Excludes: excludes}}
	if file != "" {
		if !snapshot.Covers(excludes, file) {
			return nil
		}
		s, err := diskState(filepath.Join(cmpr.c.Folder, filepath.FromSlash(file)))
		if err == nil && !s.missing {
			cmpr.now.files[file] = s
		}
		return err
	}
	dir := filepath.Join(cmpr.c.Dir, "turns.git")
	r, err := snapshot.Open(ctx, cmpr.c.Folder, dir, "refs/snapshots/compare", excludes)
	if err != nil {
		return err
	}
	r.Project(maps.Keys(start.files))
	cache, _ := e.stats.LoadOrStore(cmpr.c.Folder, &snapshot.StatCache{})
	listed, err := r.WorkFiles(ctx, cache.(*snapshot.StatCache))
	cmpr.now.turn.Excludes = r.Excludes()
	for p, f := range listed {
		path := filepath.Join(cmpr.c.Folder, filepath.FromSlash(p))
		if f.Mode != linkMode {
			cmpr.now.files[p] = state{mode: f.Mode, id: f.ID, size: -1, disk: path}
			continue
		}
		// A link's content is its target text, as Git records it.
		target, linkErr := os.Readlink(path)
		cmpr.now.files[p] = heldState(f.Mode, []byte(target))
		err = errors.Join(err, linkErr)
	}
	return err
}

// states gives each path its state at the start of the range (the first source that
// speaks for it) and at the end (the first later source that does, else the disk).
func (cmpr *comparison) states() (start, end map[string]state, err error) {
	start, end = map[string]state{}, map[string]state{}
	later := cmpr.end
	if cmpr.now != nil {
		later = append(slices.Clip(later), *cmpr.now)
	}
	for _, s := range append(slices.Clip(cmpr.start), later...) {
		for p := range s.files {
			if _, done := start[p]; done {
				continue
			}
			if st, ok := firstKnown(cmpr.start, p); ok {
				start[p] = st
			}
		}
	}
	for p := range start {
		var ok bool
		if end[p], ok = firstKnown(later, p); !ok {
			if end[p], err = diskState(diskPath(cmpr.c.Folder, p)); err != nil {
				return nil, nil, err
			}
		}
	}
	return start, end, nil
}

func firstKnown(sources []source, p string) (state, bool) {
	for _, s := range sources {
		if st, ok := s.lookup(p); ok {
			return st, true
		}
	}
	return state{}, false
}

func diskPath(project, p string) string {
	if path := filepath.FromSlash(p); filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(project, filepath.FromSlash(p))
}

// diskState reads a file's identity from disk. A file over readLimit is not read: its
// size and modification time stand in for its content. Anything that is neither a file
// nor a link has no content to compare.
func diskState(path string) (state, error) {
	// Resolve the folders first: Lstat would pass through a link in them to its target.
	dir, err := fileio.ResolveLinks(filepath.Dir(path))
	if errors.Is(err, fileio.ErrNetworkPath) {
		return state{mode: "other", size: -1}, nil
	}
	var info os.FileInfo
	if err == nil {
		path = filepath.Join(dir, filepath.Base(path))
		info, err = os.Lstat(path)
	}
	switch {
	case absent(err):
		return state{missing: true}, nil
	case err != nil:
		return state{}, err
	case info.Mode()&os.ModeSymlink != 0:
		target, err := os.Readlink(path)
		return heldState(linkMode, []byte(target)), err
	case !info.Mode().IsRegular():
		return state{mode: "other", size: -1}, nil
	case info.Size() > readLimit:
		// ponytail: a large file compares by size and time, so one changed back to its start shows as changed.
		return state{mode: gitMode(info.Mode().Perm()), id: fmt.Sprintf("size %d %s", info.Size(), info.ModTime()), size: info.Size(), disk: path}, nil
	}
	b, err := readCapped(path, readLimit)
	if absent(err) {
		return state{missing: true}, nil
	}
	return heldState(gitMode(info.Mode().Perm()), b.Data), err
}

// absent tells that no file is there, also because one stands now where a folder on the way was. Only Linux has its own
// error for that.
func absent(err error) bool { return errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) }

// readCapped reads a regular file whole when it is within the limit, otherwise only
// reports its size.
func readCapped(path string, limit int64) (snapshot.Blob, error) {
	f, info, err := fileio.OpenRegular(path)
	if err != nil {
		return snapshot.Blob{}, err
	}
	defer f.Close()
	if info.Size() > limit {
		return snapshot.Blob{Size: info.Size()}, nil
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	return snapshot.Blob{Data: data, Size: int64(len(data))}, err
}
