package session

import (
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/lang"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func historyPath(path string) string {
	return strings.TrimSuffix(path, filepath.Ext(path)) + ".history.md"
}

func (t *transcript) historyPath() string { return historyPath(t.file.Name()) }

// RemoveTranscript removes both files owned by a session.
func RemoveTranscript(path string) error {
	return errors.Join(removeIfPresent(historyPath(path)), removeIfPresent(path))
}

func removeIfPresent(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (t *transcript) openHistory(flag int) (*os.File, error) {
	path := t.historyPath()
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	name := filepath.Base(path)
	if flag&os.O_EXCL == 0 {
		info, err := root.Lstat(name)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("expected a regular history file: %s", path)
		}
	}
	return root.OpenFile(name, flag, 0600)
}

// A memory record commits an already synced section. A crash before that
// record is complete can leave extra bytes, but never a valid short section.
func (t *transcript) trimHistory(f *os.File) error {
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if info.Size() < t.historyEnd {
		return fmt.Errorf("history %s has %d bytes, transcript requires %d", f.Name(), info.Size(), t.historyEnd)
	}
	if info.Size() > t.historyEnd {
		return f.Truncate(t.historyEnd)
	}
	return nil
}

func (t *transcript) restoreHistory() (err error) {
	if t.historyEnd == 0 {
		return removeIfPresent(t.historyPath())
	}
	f, err := t.openHistory(os.O_WRONLY)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	return t.trimHistory(f)
}

func (t *transcript) appendHistory(section string) (end int64, err error) {
	flags := os.O_WRONLY
	if t.historyEnd == 0 {
		flags |= os.O_CREATE | os.O_EXCL
	}
	f, err := t.openHistory(flags)
	if err != nil {
		return 0, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	if err := t.trimHistory(f); err != nil {
		return 0, err
	}
	n, err := f.WriteAt([]byte(section), t.historyEnd)
	if err != nil {
		return 0, err
	}
	return t.historyEnd + int64(n), f.Sync()
}

func (t *transcript) readHistorySection(id int) (string, error) {
	e, err := t.get(id)
	if err != nil {
		return "", err
	}
	seg := e.Segment
	if e.Source != "memory" || seg == nil {
		return "", lang.Errorf("transcript id %d is not a history section", id)
	}
	if seg.HistoryStart < 0 || seg.HistoryEnd <= seg.HistoryStart || seg.HistoryEnd > t.historyEnd {
		return "", lang.Errorf("invalid history range for section %d", id)
	}
	f, err := t.openHistory(os.O_RDONLY)
	if err != nil {
		return "", err
	}
	defer f.Close()
	size := seg.HistoryEnd - seg.HistoryStart
	b, err := io.ReadAll(io.NewSectionReader(f, seg.HistoryStart, size))
	if err == nil && int64(len(b)) != size {
		err = io.ErrUnexpectedEOF
	}
	return string(b), err
}
