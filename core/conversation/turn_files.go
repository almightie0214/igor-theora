package conversation

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/almightie0214/igor-theora/core/fileio"
)

type turnFile struct {
	Data    []byte      `json:"data,omitempty"`
	Mode    os.FileMode `json:"mode"`
	Link    string      `json:"link,omitempty"`
	Missing bool        `json:"missing,omitzero"`
}

func fileTurnPath(dir string, seq int) string {
	return filepath.Join(dir, "turns.git", "turns", strconv.Itoa(seq)+".files.json")
}

// Resolve only the parent. A worker replaces the named file entry, including a
// symlink at the leaf. Keep the input's component order while resolving its parent.
func turnFilePath(project, path string) (string, error) {
	if !filepath.IsAbs(path) {
		path = project + string(filepath.Separator) + path
	}
	parent, name := filepath.Split(path)
	if name == "" || name == "." || name == ".." {
		return "", fmt.Errorf("파일 경로가 필요함: %s", path)
	}
	parent, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return "", err
	}
	return turnEntryPath(parent, name)
}

func captureTurnFile(path string) (turnFile, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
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
		return turnFile{}, fmt.Errorf("턴에 백업할 수 없는 파일: %s", path)
	}
}

func (x *executor) writeTurnFile(path string, write func(string) error) error {
	l := x.l
	if err := l.backupTurn(x.callCtx); err != nil {
		return err
	}
	if !l.fileTurn {
		return write(path)
	}
	l.projects.Lock()
	defer l.projects.Unlock()
	dest, err := turnFilePath(l.c.Repo, path)
	if err != nil {
		return err
	}
	manifest := fileTurnPath(l.c.Dir, l.backedUp)
	files := map[string]turnFile{}
	previous, err := fileio.ReadJSON(manifest, &files, false)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	key := fileio.NormalizedPath(dest)
	for saved := range files {
		if fileio.NormalizedPath(saved) == key {
			return write(dest)
		}
	}
	before, err := captureTurnFile(dest)
	if err != nil {
		return fmt.Errorf("턴 백업 실패: %w", err)
	}
	files[dest] = before
	data, err := json.Marshal(files)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(manifest), 0700); err != nil {
		return err
	}
	if err := fileio.WriteFile(manifest, data, 0600); err != nil {
		return err
	}
	if err := write(dest); err != nil {
		if previous == nil {
			return errors.Join(err, os.Remove(manifest))
		}
		return errors.Join(err, fileio.WriteFile(manifest, previous, 0600))
	}
	return nil
}

func (e *Engine) restoreFileTurn(project, manifest string) error {
	var files map[string]turnFile
	if _, err := fileio.ReadJSON(manifest, &files, false); err != nil {
		return err
	}
	e.settings.Lock()
	rules, err := e.loadRules()
	e.settings.Unlock()
	if err != nil {
		return err
	}
	paths := slices.Sorted(maps.Keys(files))
	for _, path := range paths {
		dest, err := turnFilePath(project, path)
		if err != nil {
			return err
		}
		if fileio.NormalizedPath(dest) != fileio.NormalizedPath(path) || rules.Decide(project, "full", "write", path).Effect == "deny" {
			return fmt.Errorf("되돌릴 파일의 위치 또는 권한이 바뀜: %s", path)
		}
		info, err := os.Lstat(path)
		if err == nil && !info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0 {
			return fmt.Errorf("되돌릴 파일의 종류가 바뀜: %s", path)
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	for _, path := range paths {
		if err := files[path].restore(path); err != nil {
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
