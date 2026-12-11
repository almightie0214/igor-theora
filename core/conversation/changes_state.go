package conversation

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/snapshot"
	"github.com/almightie0214/igor-theora/core/store"
)

// state is one file at one point. id is its Git blob ID and identifies the content;
// data or disk say where the content is when it has to be read.
type state struct {
	missing  bool
	mode, id string
	data     []byte
	disk     string
}

func (s state) same(o state) bool { return s.missing == o.missing && s.mode == o.mode && s.id == o.id }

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
		return state{mode: "120000", id: blobID([]byte(f.Link)), data: []byte(f.Link)}
	}
	return state{mode: gitMode(f.Mode), id: blobID(f.Data), data: f.Data}
}

// source is what one backup knows: a plain-folder backup the files its turn changed,
// a Git backup every file Git keeps in the project.
type source struct {
	files map[string]state // by display path
	git   bool
	turn  snapshot.Turn
}

func loadSource(ctx context.Context, c store.Conversation, b backup) (source, error) {
	s := source{files: map[string]state{}, git: !b.files}
	if b.files {
		saved := map[string]turnFile{}
		_, err := fileio.ReadJSON(fileTurnPath(c.Dir, b.seq), &saved, false)
		for path, f := range saved {
			s.files[displayPath(c.Repo, path)] = savedState(f)
		}
		return s, err
	}
	if _, err := fileio.ReadJSON(turnPath(c.Dir, b.seq), &s.turn, false); err != nil {
		return s, err
	}
	listed, err := snapshot.SavedFiles(ctx, filepath.Join(c.Dir, "turns.git"), s.turn.Tree)
	for p, f := range listed {
		s.files[p] = state{mode: f.Mode, id: f.ID}
	}
	return s, err
}

// comparison holds the sources of one range: [i, j) give each file's start, the
// sources from j on and then the disk its end.
type comparison struct {
	c          store.Conversation
	start, end []source
	// domain is every path a Git listing of the range holds: a Git source knows such a
	// path even where its tree lacks it (the file did not exist then).
	domain map[string]bool
	now    map[string]state // the work tree as Git would record it, when the range has a Git backup
}

func (e *Engine) compare(ctx context.Context, c store.Conversation, list []backup, i, j int, file string) (*comparison, error) {
	cmpr := &comparison{c: c, domain: map[string]bool{}}
	first, err := cmpr.loadStart(ctx, list[i:j])
	if err == nil {
		err = cmpr.loadEnd(ctx, list[j:], first != nil)
	}
	if err != nil || first == nil {
		return cmpr, err
	}
	for p := range first.files {
		cmpr.domain[p] = true
	}
	if last := len(cmpr.end) - 1; last >= 0 && cmpr.end[last].git {
		for p := range cmpr.end[last].files {
			cmpr.domain[p] = true
		}
		return cmpr, nil
	}
	return cmpr, e.scanNow(ctx, cmpr, first.turn, file)
}

// loadStart reads the range's backups and returns its first Git backup, if any. Later
// Git backups add nothing to the start: the first one already knows every path.
func (cmpr *comparison) loadStart(ctx context.Context, list []backup) (*source, error) {
	first := -1
	for _, b := range list {
		if !b.files && first >= 0 {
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

// loadEnd reads the backups after the range up to the first Git backup, which knows every
// path of the domain; without a Git start it stops once each listed file has an end.
func (cmpr *comparison) loadEnd(ctx context.Context, list []backup, git bool) error {
	for _, b := range list {
		if !git && b.files && cmpr.resolved() {
			return nil
		}
		s, err := loadSource(ctx, cmpr.c, b)
		if err != nil {
			return err
		}
		cmpr.end = append(cmpr.end, s)
		if s.git {
			return nil
		}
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

// scanNow lists the work tree for the end of a Git range. One file's patch reads only
// that file: the list it came from already showed that Git keeps it.
func (e *Engine) scanNow(ctx context.Context, cmpr *comparison, start snapshot.Turn, file string) error {
	cmpr.now = map[string]state{}
	if file != "" {
		if !filepath.IsLocal(filepath.FromSlash(file)) {
			return nil
		}
		s, err := diskState(filepath.Join(cmpr.c.Repo, filepath.FromSlash(file)))
		if err == nil && !s.missing {
			cmpr.now[file], cmpr.domain[file] = s, true
		}
		return err
	}
	dir := filepath.Join(cmpr.c.Dir, "turns.git")
	r, err := snapshot.Open(ctx, cmpr.c.Repo, dir, "refs/snapshots/compare", start.Excludes)
	if err != nil {
		return err
	}
	cache, _ := e.stats.LoadOrStore(cmpr.c.Repo, &snapshot.StatCache{})
	listed, err := r.WorkFiles(ctx, cache.(*snapshot.StatCache))
	for p, f := range listed {
		cmpr.now[p] = state{mode: f.Mode, id: f.ID, disk: filepath.Join(cmpr.c.Repo, filepath.FromSlash(p))}
		cmpr.domain[p] = true
	}
	return err
}

func lookup(s source, domain map[string]bool, p string) (state, bool) {
	st, ok := s.files[p]
	if !ok && s.git && domain[p] {
		return state{missing: true}, true
	}
	return st, ok
}

// states gives each path its state at the start of the range (the first source that
// knows it) and at the end (the first later source that knows it, else the disk).
func (cmpr *comparison) states() (start, end map[string]state, err error) {
	start, end = map[string]state{}, map[string]state{}
	for _, s := range cmpr.start {
		known := s.files
		if s.git {
			known = map[string]state{}
			for p := range cmpr.domain {
				known[p], _ = lookup(s, cmpr.domain, p)
			}
		}
		for p, st := range known {
			if _, ok := start[p]; !ok {
				start[p] = st
			}
		}
	}
	for p := range start {
		var found bool
		for _, s := range cmpr.end {
			if end[p], found = lookup(s, cmpr.domain, p); found {
				break
			}
		}
		switch {
		case found:
		case cmpr.now != nil && cmpr.domain[p]:
			var ok bool
			if end[p], ok = cmpr.now[p]; !ok {
				end[p] = state{missing: true}
			}
		default:
			if end[p], err = diskState(diskPath(cmpr.c.Repo, p)); err != nil {
				return nil, nil, err
			}
		}
	}
	return start, end, nil
}

func diskPath(project, p string) string {
	if path := filepath.FromSlash(p); filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(project, filepath.FromSlash(p))
}

// diskState reads a file's identity from disk without keeping more than readLimit of it.
// Anything that is neither a file nor a link has no content to compare.
func diskState(path string) (state, error) {
	// Resolve the folders first: Lstat would pass through a link in them to its target.
	dir, err := fileio.ResolveLinks(filepath.Dir(path))
	if errors.Is(err, fileio.ErrNetworkPath) {
		return state{mode: "other"}, nil
	}
	var info os.FileInfo
	if err == nil {
		path = filepath.Join(dir, filepath.Base(path))
		info, err = os.Lstat(path)
	}
	switch {
	case errors.Is(err, os.ErrNotExist):
		return state{missing: true}, nil
	case err != nil:
		return state{}, err
	case info.Mode()&os.ModeSymlink != 0:
		target, err := os.Readlink(path)
		return state{mode: "120000", id: blobID([]byte(target)), data: []byte(target)}, err
	case !info.Mode().IsRegular():
		return state{mode: "other"}, nil
	}
	b, id, err := readCapped(path)
	if err != nil || b.Data == nil && b.Size == 0 && id == "" {
		return state{missing: true}, err
	}
	return state{mode: gitMode(info.Mode().Perm()), id: id, data: b.Data, disk: path}, nil
}

// readCapped reads a regular file, keeping at most readLimit of it, and returns its
// Git blob ID. A file that is gone reads as no blob and no ID.
func readCapped(path string) (snapshot.Blob, string, error) {
	f, info, err := fileio.OpenRegular(path)
	if errors.Is(err, os.ErrNotExist) {
		return snapshot.Blob{}, "", nil
	}
	if err != nil {
		return snapshot.Blob{}, "", err
	}
	defer f.Close()
	h := sha1.New()
	fmt.Fprintf(h, "blob %d\x00", info.Size())
	if info.Size() > readLimit {
		n, err := io.Copy(h, f)
		if err == nil && n != info.Size() {
			err = fmt.Errorf("읽는 사이에 바뀜: %s", path)
		}
		return snapshot.Blob{Size: n}, hex.EncodeToString(h.Sum(nil)), err
	}
	data, err := io.ReadAll(io.TeeReader(f, h))
	if err == nil && int64(len(data)) != info.Size() {
		err = fmt.Errorf("읽는 사이에 바뀜: %s", path)
	}
	return snapshot.Blob{Data: data, Size: int64(len(data))}, hex.EncodeToString(h.Sum(nil)), err
}
