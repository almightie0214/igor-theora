package fileio

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func ReadLocalDir(source *os.File, dir string) ([]fs.DirEntry, error) {
	if dir == "." {
		return source.ReadDir(-1)
	}
	f, err := OpenLocal(source, dir, true)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return f.ReadDir(-1)
}

// ErrNotRegular marks a path that is not a regular file: a folder, device, FIFO or socket.
var ErrNotRegular = errors.New("일반 파일이 아님")

// NetworkPath reports a UNC share or a device namespace path (\\host\share, \\?\, \\.\).
// Touching one, even to read its attributes, can reach another machine.
func NetworkPath(path string) bool {
	v := filepath.VolumeName(path)
	return strings.HasPrefix(v, `\\`) || strings.HasPrefix(v, "//")
}

// OpenRegular opens a local regular file for reading. It refuses network and device
// paths by their text, checks the type before opening, and opens without waiting,
// so a file swapped for a FIFO in between cannot block the caller.
func OpenRegular(path string) (*os.File, fs.FileInfo, error) {
	if NetworkPath(path) {
		return nil, nil, fmt.Errorf("네트워크·장치 경로는 열지 않음: %s", path)
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("%w: %s", ErrNotRegular, path)
	}
	f, err := os.OpenFile(path, os.O_RDONLY|nonBlocking, 0)
	if err != nil {
		return nil, nil, err
	}
	opened, err := f.Stat()
	if err == nil && (!opened.Mode().IsRegular() || !os.SameFile(info, opened)) {
		err = fmt.Errorf("%w: 여는 사이에 바뀜: %s", ErrNotRegular, path)
	}
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	return f, opened, nil
}
