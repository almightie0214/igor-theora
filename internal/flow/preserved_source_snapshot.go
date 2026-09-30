package flow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
)

// PreservedSourceNativeSnapshot isolates opaque evidence bytes, never active
// lifecycle rows. SQLite's WAL reader may mutate SHM reader marks even in mode=ro;
// it therefore reads only this temporary copy. Original path identity remains in
// the owner's seal. The current configured private storage owns the scratch slot.
func PreservedSourceNativeSnapshot(ctx context.Context, original string, current *sql.DB) (path string, cleanup func() error, err error) {
	root := os.TempDir()
	if current != nil {
		var sequence int
		var name, file string
		if err = current.QueryRowContext(ctx, `PRAGMA database_list`).Scan(&sequence, &name, &file); err != nil {
			return "", nil, err
		}
		if file != "" {
			root = filepath.Join(filepath.Dir(file), "scratch", "preserved-source")
		}
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return "", nil, err
	}
	directory, err := os.MkdirTemp(root, "native-")
	if err != nil {
		return "", nil, err
	}
	cleanup = func() error { return os.RemoveAll(directory) }
	defer func() {
		if err != nil {
			err = errors.Join(err, cleanup())
		}
	}()
	path = filepath.Join(directory, "evidence.sqlite3")
	before, err := copyPreservedSourceFiles(original, path)
	if err != nil {
		return "", cleanup, err
	}
	after, err := preservedSnapshotFingerprints(original)
	if err != nil || !reflect.DeepEqual(before, after) {
		return "", cleanup, errors.Join(ErrStaleRun, err)
	}
	copied, err := preservedSnapshotFingerprints(path)
	if err != nil || !reflect.DeepEqual(before, copied) {
		return "", cleanup, errors.Join(ErrStaleRun, err)
	}
	return path, cleanup, nil
}

type preservedSnapshotFile struct {
	Digest  [32]byte
	Size    int64
	Missing bool
}

func preservedSnapshotFingerprints(path string) (out []preservedSnapshotFile, err error) {
	for _, suffix := range []string{"", "-wal", "-shm"} {
		file, e := os.Open(path + suffix)
		if errors.Is(e, os.ErrNotExist) && suffix != "" {
			out = append(out, preservedSnapshotFile{Missing: true})
			continue
		}
		if e != nil {
			return nil, e
		}
		hash := sha256.New()
		size, e := io.Copy(hash, file)
		e = errors.Join(e, file.Close())
		if e != nil {
			return nil, e
		}
		var digest [32]byte
		copy(digest[:], hash.Sum(nil))
		out = append(out, preservedSnapshotFile{Digest: digest, Size: size})
	}
	return out, nil
}

func copyPreservedSourceFiles(original, destination string) ([]preservedSnapshotFile, error) {
	before, err := preservedSnapshotFingerprints(original)
	if err != nil {
		return nil, err
	}
	for i, suffix := range []string{"", "-wal", "-shm"} {
		if before[i].Missing {
			continue
		}
		if err = copyPreservedSourceFile(original+suffix, destination+suffix); err != nil {
			return nil, err
		}
	}
	return before, nil
}

func copyPreservedSourceFile(original, destination string) error {
	from, err := os.Open(original)
	if err != nil {
		return err
	}
	defer from.Close()
	to, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(to, from)
	return errors.Join(err, to.Close())
}
