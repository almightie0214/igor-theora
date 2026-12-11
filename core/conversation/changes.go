package conversation

import (
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/fileio"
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

func (e *Engine) turnStarts(c store.Conversation) ([]TurnStart, error) {
	list, err := backups(c.Dir)
	if err != nil {
		return nil, err
	}
	out := make([]TurnStart, 0, len(list))
	for _, b := range list {
		w, err := e.Store.HumanWord(c.ID, b.seq)
		if err != nil {
			return nil, err
		}
		out = append(out, TurnStart{b.seq, w.RecordedAt})
	}
	return out, nil
}

// Changes compares files over a turn or the whole conversation. Paths are relative
// to the project with forward slashes, or absolute for files written outside it.
type Changes struct {
	From      int                  `json:"from"`
	To        int                  `json:"to"` // the turn whose start ends the range; 0 = now
	Files     []snapshot.FileCount `json:"files,omitempty"`
	Patch     string               `json:"patch,omitempty"`
	Truncated bool                 `json:"truncated"`
}

type filePair struct {
	path          string
	before, after []byte
}

// Changes reads the turn backups only. turn is a turn number or "all" (before the
// first turn → now). With file set it returns that file's patch.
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
	i := 0
	if turn != "all" {
		seq, err := strconv.Atoi(turn)
		i = slices.IndexFunc(list, func(b backup) bool { return b.seq == seq })
		if err != nil || i < 0 {
			return out, os.ErrNotExist
		}
	}
	// ponytail: a range uses the kind of its first backup; a project that switches
	// between Git and plain-folder backups mid-conversation compares like-for-like only.
	j := -1
	if turn != "all" {
		j = slices.IndexFunc(list[i+1:], func(b backup) bool { return b.files == list[i].files })
		if j >= 0 {
			j += i + 1
		}
	}
	out.From = list[i].seq
	if j >= 0 {
		out.To = list[j].seq
	}
	var pairs []filePair
	if list[i].files {
		pairs, err = filePairs(c, list, i, turn == "all", file)
	} else {
		pairs, err = gitPairs(ctx, c, list, i, j, file)
	}
	if err != nil {
		return out, err
	}
	out.Files = []snapshot.FileCount{}
	for _, p := range pairs {
		added, deleted, patch, truncated, binary := lineDiff(p.before, p.after)
		if file != "" {
			out.Patch, out.Truncated = patch, truncated
			break
		}
		f := snapshot.FileCount{Path: p.path}
		if !binary {
			f.Added, f.Deleted = &added, &deleted
		}
		out.Files = append(out.Files, f)
	}
	return out, nil
}

func readDisk(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(path)
		return []byte(target), err
	}
	return fileio.ReadFile(path)
}

// gitPairs compares the snapshot before turn i with the one before turn j, or the work tree when j < 0.
func gitPairs(ctx context.Context, c store.Conversation, list []backup, i, j int, file string) ([]filePair, error) {
	if file != "" && (!filepath.IsLocal(file) || file == "." || filepath.ToSlash(filepath.Clean(file)) != file) {
		return nil, errors.New("올바르지 않은 파일 경로")
	}
	dir := filepath.Join(c.Dir, "turns.git")
	before, after, err := gitStates(ctx, c, dir, list, i, j, file == "")
	if err != nil {
		return nil, err
	}
	paths := []string{file}
	if file == "" {
		paths = changedPaths(before, after)
	}
	var ids []string
	for _, p := range paths {
		ids = append(ids, before[p].ID)
		if j >= 0 {
			ids = append(ids, after[p].ID)
		}
	}
	blobs, err := snapshot.ReadBlobs(ctx, dir, slices.DeleteFunc(ids, func(id string) bool { return id == "" }))
	if err != nil {
		return nil, err
	}
	pairs := make([]filePair, len(paths))
	for n, p := range paths {
		pairs[n] = filePair{p, blobs[before[p].ID], blobs[after[p].ID]}
		if j < 0 {
			if pairs[n].after, err = readDisk(filepath.Join(c.Repo, filepath.FromSlash(p))); err != nil {
				return nil, err
			}
		}
	}
	return pairs, nil
}

func savedFiles(ctx context.Context, c store.Conversation, dir string, seq int) (snapshot.Turn, map[string]snapshot.File, error) {
	var t snapshot.Turn
	if _, err := fileio.ReadJSON(turnPath(c.Dir, seq), &t, false); err != nil {
		return t, nil, err
	}
	files, err := snapshot.SavedFiles(ctx, dir, t.Tree)
	return t, files, err
}

// gitStates lists the files before turn i and after the range. The work tree is
// scanned only for the file list; a single file's patch reads it from disk.
func gitStates(ctx context.Context, c store.Conversation, dir string, list []backup, i, j int, scan bool) (before, after map[string]snapshot.File, err error) {
	start, before, err := savedFiles(ctx, c, dir, list[i].seq)
	if err != nil {
		return nil, nil, err
	}
	switch {
	case j >= 0:
		_, after, err = savedFiles(ctx, c, dir, list[j].seq)
	case scan:
		var r *snapshot.Repo
		if r, err = snapshot.Open(ctx, c.Repo, dir, "refs/snapshots/"+strconv.Itoa(list[i].seq), start.Excludes); err == nil {
			after, err = r.WorkFiles(ctx)
		}
	}
	return before, after, err
}

func changedPaths(before, after map[string]snapshot.File) []string {
	var paths []string
	for p, f := range before {
		if after[p] != f {
			paths = append(paths, p)
		}
	}
	for p := range after {
		if _, ok := before[p]; !ok {
			paths = append(paths, p)
		}
	}
	slices.Sort(paths)
	return paths
}

func (f turnFile) bytes() []byte {
	if f.Link != "" {
		return []byte(f.Link)
	}
	return f.Data
}

type savedFile struct {
	path          string
	before, after *turnFile
}

// filePairs compares a plain folder's saved files. A file's state after turn i is
// in the next manifest that saved it, otherwise on disk.
func filePairs(c store.Conversation, list []backup, i int, all bool, file string) ([]filePair, error) {
	saved, err := savedStates(c, list, i, all)
	if err != nil {
		return nil, err
	}
	var pairs []filePair
	for _, s := range saved {
		name := displayPath(c.Repo, s.path)
		if file != "" && name != file {
			continue
		}
		if s.after == nil {
			disk, err := captureTurnFile(s.path)
			if err != nil {
				return nil, err
			}
			s.after = &disk
		}
		b, a := s.before, s.after
		if b.Missing != a.Missing || b.Link != a.Link || string(b.Data) != string(a.Data) {
			pairs = append(pairs, filePair{name, b.bytes(), a.bytes()})
		}
	}
	slices.SortFunc(pairs, func(a, b filePair) int { return strings.Compare(a.path, b.path) })
	return pairs, nil
}

// savedStates reads manifests from turn i on. For one turn it stops once every
// file it saved has a later state; for the whole conversation the first state is enough.
func savedStates(c store.Conversation, list []backup, i int, all bool) ([]*savedFile, error) {
	byKey := map[string]*savedFile{}
	var order []*savedFile
	for n := i; n < len(list); n++ {
		if n > i && !all && !slices.ContainsFunc(order, func(s *savedFile) bool { return s.after == nil }) {
			break
		}
		if !list[n].files {
			continue
		}
		files := map[string]turnFile{}
		if _, err := fileio.ReadJSON(fileTurnPath(c.Dir, list[n].seq), &files, false); err != nil {
			return nil, err
		}
		for path, f := range files {
			key := fileio.NormalizedPath(path)
			if s := byKey[key]; s == nil && (n == i || all) {
				byKey[key] = &savedFile{path: path, before: &f}
				order = append(order, byKey[key])
			} else if s != nil && s.after == nil && !all {
				s.after = &f
			}
		}
	}
	return order, nil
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

// FileText is a file as the console shows it: text up to a cap, or a raster image.
type FileText struct {
	Path      string `json:"path"`
	Text      string `json:"text,omitempty"`
	Image     string `json:"image,omitempty"`
	Binary    bool   `json:"binary,omitzero"`
	Size      int64  `json:"size"`
	Truncated bool   `json:"truncated"`
}

const fileLimit = 512 << 10

// File reads any path the console names; a relative path starts at the project.
// The console token already carries shell access, so the path is not confined.
func (e *Engine) File(id, path string) (FileText, error) {
	var out FileText
	c, err := e.Store.Conversation(id)
	if err != nil {
		return out, err
	}
	if path == "" {
		return out, errors.New("경로가 필요함")
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(c.Repo, filepath.FromSlash(path))
	}
	out.Path = path
	f, err := os.Open(path)
	if err != nil {
		return out, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return out, err
	}
	if info.IsDir() {
		return out, fmt.Errorf("폴더는 볼 수 없음: %s", path)
	}
	out.Size = info.Size()
	data, err := io.ReadAll(io.LimitReader(f, fileLimit))
	if err != nil {
		return out, err
	}
	out.Truncated = out.Size > int64(len(data))
	ext := strings.ToLower(filepath.Ext(path))
	if image := map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true}[ext]; image && !out.Truncated {
		out.Image = "data:" + mime.TypeByExtension(ext) + ";base64," + base64.StdEncoding.EncodeToString(data)
		return out, nil
	}
	if isBinary(data) {
		out.Binary = true
		return out, nil
	}
	if out.Truncated {
		// Cut at a line end so the last line shown is whole.
		if n := strings.LastIndexByte(string(data), '\n'); n >= 0 {
			data = data[:n+1]
		}
	}
	out.Text = strings.ToValidUTF8(string(data), string(utf8.RuneError))
	return out, nil
}
