package studio

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// ObserveWorktreeContentIdentity binds the current owned checkout HEAD and every
// publish-relevant filesystem byte. It is read-only and intentionally ignores
// only the worktree's administrative .git pointer.
func ObserveWorktreeContentIdentity(ctx context.Context, r WorktreeReceipt) ([32]byte, error) {
	var out [32]byte
	if err := ValidateWorktreeReceipt(ctx, r); err != nil {
		return out, err
	}
	head, err := worktreeCommand(ctx, r.Path, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return out, err
	}
	h := sha256.New()
	writeWorktreeIdentityPart(h, []byte(head))
	err = filepath.WalkDir(r.Path, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, err := filepath.Rel(r.Path, path)
		if err != nil || rel == "." {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == ".git" {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		writeWorktreeIdentityPart(h, []byte(rel))
		writeWorktreeIdentityPart(h, []byte(info.Mode().Type().String()))
		var executable [1]byte
		if info.Mode().Perm()&0111 != 0 {
			executable[0] = 1
		}
		writeWorktreeIdentityPart(h, executable[:])
		if info.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			writeWorktreeIdentityPart(h, []byte(target))
			return nil
		}
		if !info.Mode().IsRegular() {
			return errors.New("worktree contains unsupported special file")
		}
		var size [8]byte
		binary.BigEndian.PutUint64(size[:], uint64(info.Size()))
		h.Write(size[:])
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(h, file)
		closeErr := file.Close()
		return errors.Join(copyErr, closeErr)
	})
	if err != nil {
		return out, err
	}
	copy(out[:], h.Sum(nil))
	return out, nil
}

func writeWorktreeIdentityPart(w io.Writer, value []byte) {
	var size [8]byte
	binary.BigEndian.PutUint64(size[:], uint64(len(value)))
	_, _ = w.Write(size[:])
	_, _ = w.Write(value)
}
