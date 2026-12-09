package fileio

import (
	"io/fs"
	"os"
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
