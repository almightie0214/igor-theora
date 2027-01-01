package conversation

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

type turnFile struct {
	Data    []byte      `json:"data,omitempty"`
	Mode    os.FileMode `json:"mode"`
	Link    string      `json:"link,omitempty"`
	Missing bool        `json:"missing,omitzero"`
	// Blob names the content in the store of the turns, in place of Data and Link. Left is for a file that the backup of the
	// turn leaves out: what the conversation made of it, by contentName.
	Blob string  `json:"blob,omitempty"`
	Left *string `json:"left,omitempty"`
}

func fileTurnPath(dir, name string) string {
	return filepath.Join(dir, "turns.git", "turns", name+".files.json")
}

// Resolve only the parent. A worker replaces the named file entry, including a
// symlink at the leaf. Keep the input's component order while resolving its parent.
func turnFilePath(folder, path string) (string, error) {
	if !filepath.IsAbs(path) {
		path = folder + string(filepath.Separator) + path
	}
	parent, name := filepath.Split(path)
	if name == "" || name == "." || name == ".." {
		return "", lang.Errorf("파일 경로가 필요함: %s", path)
	}
	parent, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return "", err
	}
	return turnEntryPath(parent, name)
}

func captureTurnFile(path string) (turnFile, error) {
	info, err := os.Lstat(path)
	if absent(err) {
		return turnFile{Missing: true}, nil
	}
	if err != nil {
		return turnFile{}, err
	}
	switch {
	case info.Mode().IsRegular():
		data, err := fileio.ReadFile(path)
		return turnFile{Data: data, Mode: info.Mode().Perm()}, err
	case info.Mode()&os.ModeSymlink != 0:
		target, err := os.Readlink(path)
		return turnFile{Link: target}, err
	default:
		return turnFile{}, fmt.Errorf("%w: %s", errNotFile, path)
	}
}

// errNotFile marks a target that is neither a file nor a link. Writing to it
// fails too, so only that call ends; the turn keeps its backup.
var errNotFile = lang.Errorf("파일도 링크도 아니어서 쓸 수 없음")

func (x *executor) writeTurnFile(path string, create bool, write func(string) error) error {
	l := x.l
	if err := l.backupTurn(x.callCtx); err != nil {
		return err
	}
	if err := l.stillLet(); err != nil {
		return err
	}
	if create {
		name := path
		if !filepath.IsAbs(name) {
			name = l.c.Folder + string(filepath.Separator) + name
		}
		parent, _ := filepath.Split(name)
		if err := x.host.MakeDirectory(parent); err != nil {
			return err
		}
	}
	if !l.fileTurn {
		return write(path)
	}
	return l.writeSaved(path, write)
}

// writeSaved keeps the file as it was before the turn's first change to it.
func (l *live) writeSaved(path string, write func(string) error) error {
	l.projects.Lock()
	defer l.projects.Unlock()
	if err := l.stillLet(); err != nil {
		return err
	}
	dest, err := turnFilePath(l.c.Folder, path)
	if err != nil {
		return err
	}
	manifest := fileTurnPath(l.c.Dir, strconv.Itoa(l.backedUp))
	previous, saved, err := saveTurnFile(manifest, dest)
	if errors.Is(err, errNotFile) {
		return err
	}
	if err != nil {
		// A turn restores all of its files or none: drop what it saved so far.
		if drop := os.Remove(manifest); drop != nil && !errors.Is(drop, os.ErrNotExist) {
			err = lang.Errorf("%w · 남은 백업 정리 실패: %w", err, drop)
		}
		if err := l.loseTurn(err); err != nil {
			return err
		}
		return write(dest)
	}
	if !saved {
		return write(dest)
	}
	if err := write(dest); err != nil {
		if previous == nil {
			return errors.Join(err, os.Remove(manifest))
		}
		return errors.Join(err, fileio.WriteFile(manifest, previous, 0600))
	}
	return nil
}

// saveTurnFile records dest's contents before the turn's first change to it.
// It returns the manifest as it was, and whether it added dest.
func saveTurnFile(manifest, dest string) (previous []byte, saved bool, err error) {
	files := map[string]turnFile{}
	previous, err = fileio.ReadJSON(manifest, &files, false)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, false, err
	}
	key := fileio.NormalizedPath(dest)
	for name := range files {
		if fileio.NormalizedPath(name) == key {
			return previous, false, nil
		}
	}
	before, err := captureTurnFile(dest)
	if err != nil {
		return nil, false, err
	}
	files[dest] = before
	data, err := json.Marshal(files)
	if err != nil {
		return nil, false, err
	}
	if err := os.MkdirAll(filepath.Dir(manifest), 0700); err != nil {
		return nil, false, err
	}
	return previous, true, fileio.WriteFile(manifest, data, 0600)
}

// checkRestore finds out before any file is written that each is still where it was, may be written, and is a file.
func (e *Engine) checkRestore(c store.Conversation, paths ...string) error {
	folder := folderOf(c)
	e.settings.Lock()
	rules, err := e.loadRules()
	e.settings.Unlock()
	if err != nil {
		return err
	}
	for _, path := range paths {
		dest, err := turnFilePath(folder, path)
		if err != nil {
			return err
		}
		if fileio.NormalizedPath(dest) != fileio.NormalizedPath(path) || rules.Decide(placeOf(c), "full", "write", path).Effect == "deny" {
			return lang.Errorf("되돌릴 파일의 위치 또는 권한이 바뀜: %s", path)
		}
		info, err := os.Lstat(path)
		if err == nil && !info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0 {
			return lang.Errorf("되돌릴 파일의 종류가 바뀜: %s", path)
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (f turnFile) restore(path string) error {
	if f.Missing {
		err := os.Remove(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if f.Link == "" {
		return fileio.WriteFile(path, f.Data, f.Mode)
	}
	tmp := filepath.Join(filepath.Dir(path), ".theora-link-"+rand.Text())
	if err := os.Symlink(f.Link, tmp); err != nil {
		return err
	}
	if err := fileio.Rename(tmp, path); err != nil {
		return errors.Join(err, os.Remove(tmp))
	}
	return nil
}
