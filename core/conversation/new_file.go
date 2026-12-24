package conversation

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/lang"
)

// ErrFileExists says that a new file was not made because its name is taken.
var ErrFileExists = lang.Errorf("이미 있는 파일이라 덮어쓰지 않았습니다")

// NewFile writes words into a file of the project that is not there yet. The path stays inside the
// project, also through links.
func (e *Engine) NewFile(id, path, text string) error {
	full, err := e.FilePath(id, path)
	if err != nil {
		return err
	}
	item, err := e.Store.ArchiveItem(id)
	if err != nil {
		return err
	}
	name, err := filepath.Rel(item.Folder, full)
	if err != nil || !filepath.IsLocal(name) || name == "." {
		return lang.Errorf("프로젝트 안의 경로여야 함: %s", path)
	}
	root, err := os.OpenRoot(item.Folder)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.MkdirAll(filepath.Dir(name), 0755); err != nil {
		return err
	}
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if errors.Is(err, os.ErrExist) {
		return lang.Errorf("%w: %s", ErrFileExists, path)
	}
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	if err = errors.Join(err, f.Close()); err != nil {
		return errors.Join(err, root.Remove(name))
	}
	return nil
}
