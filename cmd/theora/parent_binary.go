package main

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/fileio"
)

type parentReplacement struct {
	head, old string
	release   func() error
}

func (r *parentReplacement) accept(ctx context.Context, binary string, opts parentOptions) (err error) {
	if err := r.complete(binary, opts); err != nil {
		return err
	}
	release, err := codex.LockFile(ctx, binary+".lock")
	if err != nil {
		return err
	}
	defer func() {
		if r.release == nil {
			err = errors.Join(err, release())
		}
	}()
	if _, err := os.Lstat(binary + ".new"); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	head, err := opts.revision(ctx, binary+".new")
	if err != nil {
		return err
	}
	prior, err := opts.revision(ctx, binary)
	if err != nil {
		return err
	}
	old := binary + ".old-" + prior[:12]
	if err := fileio.Rename(binary, old); err != nil {
		return err
	}
	if err := fileio.Rename(binary+".new", binary); err != nil {
		return errors.Join(err, fileio.Rename(old, binary))
	}
	r.head, r.old, r.release = head, old, release
	return nil
}

func (r *parentReplacement) finish() error {
	if r.release == nil {
		return nil
	}
	release := r.release
	r.release, r.old = nil, ""
	return release()
}

// Cleanup never waits: another supervisor may still need its old image for an in-progress switch.
func cleanBinary(binary string, remove func(string) error) (err error) {
	release, acquired, err := codex.TryLockFile(binary + ".lock")
	if err != nil || !acquired {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
	entries, err := os.ReadDir(filepath.Dir(binary))
	if err != nil {
		return err
	}
	for _, entry := range entries {
		suffix, ok := strings.CutPrefix(entry.Name(), filepath.Base(binary)+".old-")
		if !ok || len(suffix) != 12 || entry.IsDir() {
			continue
		}
		if _, err := hex.DecodeString(suffix); err != nil {
			continue
		}
		// Windows may keep an image open; leave it for the next cleanup attempt.
		_ = remove(filepath.Join(filepath.Dir(binary), entry.Name()))
	}
	return nil
}

func binaryEntry() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(path)
}

func binaryVersion(value string) (string, error) {
	fields := strings.Fields(value)
	if len(fields) == 0 {
		return "", fmt.Errorf("binary version has no revision")
	}
	head := fields[len(fields)-1]
	if len(head) != 40 && len(head) != 64 {
		return "", fmt.Errorf("binary revision is not a full commit id")
	}
	if _, err := hex.DecodeString(head); err != nil {
		return "", fmt.Errorf("binary revision: %w", err)
	}
	return strings.ToLower(head), nil
}

func (r *parentReplacement) complete(binary string, opts parentOptions) error {
	if err := r.finish(); err != nil {
		return err
	}
	if err := cleanBinary(binary, os.Remove); err != nil {
		opts.logger.Warn("binary cleanup failed", "error", err)
	}
	return nil
}
