package snapshot

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Restore materializes id without moving the latest snapshot ref. Protected
// entries, including paths the base ignore rules skip, stay in place. A
// protected directory-to-file conflict is reported before any changes. After an I/O error it is safe to retry the same restore.
func (r *Repo) Restore(ctx context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	target, err := r.tree(ctx, id)
	if err != nil {
		return err
	}
	maps.DeleteFunc(target, func(name string, _ entry) bool { return r.Excluded(name) })
	// A snapshot taken before the base was pinned may hold ignored files.
	skip, err := r.ignored(ctx, slices.Collect(maps.Keys(target)), false)
	if err != nil {
		return err
	}
	maps.DeleteFunc(target, func(name string, _ entry) bool { return skip[name] })
	return r.restoreTree(ctx, target)
}

func (r *Repo) restoreTree(ctx context.Context, target map[string]entry) error {
	current, err := r.scan(ctx, target)
	if err != nil {
		return err
	}
	if err := r.restoreDirectories(current, target); err != nil {
		return err
	}
	return r.restoreFiles(ctx, current.files, target)
}

func (r *Repo) restoreDirectories(current inventory, target map[string]entry) error {
	dirs := make(map[string]bool)
	keepParents := func(name string) {
		for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
			dirs[dir] = true
		}
	}
	for _, name := range current.protected {
		keepParents(name)
	}
	protectedDirs := make(map[string]bool)
	for dir := range dirs {
		protectedDirs[pathKey(dir)] = true
	}
	for name := range target {
		if protectedDirs[pathKey(name)] {
			return fmt.Errorf("restoring %q would remove a protected entry", name)
		}
	}
	spelled := make(map[string]string) // by pathKey, as target has it
	for name := range target {
		keepParents(name)
		for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
			spelled[pathKey(dir)] = dir
		}
	}
	for _, name := range current.remove {
		if err := os.Remove(filepath.Join(r.work, name)); err != nil {
			return err
		}
	}
	for _, dir := range slices.Backward(current.dirs) {
		if err := r.settleDirectory(dir, dirs, spelled); err != nil {
			return err
		}
	}
	// Create missing parents in order. An existing entry under an unexpected
	// spelling (e.g. an NTFS short name for an excluded directory) is a conflict.
	for _, dir := range slices.Sorted(maps.Keys(dirs)) {
		if err := os.Mkdir(filepath.Join(r.work, dir), 0755); err != nil {
			return err
		}
	}
	return nil
}

// settleDirectory removes a directory in which nothing is to lie. One of which only the case of the name changes takes along
// what stays in it.
func (r *Repo) settleDirectory(dir string, dirs map[string]bool, spelled map[string]string) error {
	if !dirs[dir] {
		return os.Remove(filepath.Join(r.work, dir))
	}
	delete(dirs, dir)
	as := cmp.Or(spelled[pathKey(dir)], dir)
	if as == dir {
		return nil
	}
	delete(dirs, as)
	return os.Rename(filepath.Join(r.work, dir), filepath.Join(r.work, as))
}

func (r *Repo) restoreFiles(ctx context.Context, files, target map[string]entry) error {
	var names []string
	var ids strings.Builder
	for _, name := range slices.Sorted(maps.Keys(target)) {
		existing, ok := files[name]
		if existing == target[name] {
			continue
		}
		if !ok {
			_, err := os.Lstat(filepath.Join(r.work, name))
			if err == nil {
				return fmt.Errorf("unrecognized existing path for snapshot entry %q", name)
			}
			if !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		names = append(names, name)
		fmt.Fprintln(&ids, target[name].oid)
	}
	if len(names) == 0 {
		return nil
	}
	cmd := r.command(ctx, "cat-file", "--batch")
	var stderr bytes.Buffer
	cmd.Stdin, cmd.Stderr = strings.NewReader(ids.String()), &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	reader := bufio.NewReader(out)
	for _, name := range names {
		if err = restoreBlob(reader, filepath.Join(r.work, name), target[name]); err != nil {
			break
		}
	}
	out.Close()
	if waitErr := cmd.Wait(); waitErr != nil {
		return fmt.Errorf("read snapshot: %w: %s", errors.Join(err, waitErr), stderr.String())
	}
	return err
}

func restoreBlob(r *bufio.Reader, dest string, e entry) (err error) {
	header, err := r.ReadString('\n')
	if err != nil {
		return err
	}
	size, ok := strings.CutPrefix(strings.TrimSuffix(header, "\n"), e.oid+" blob ")
	n, err := strconv.ParseInt(size, 10, 64)
	if !ok || err != nil || n < 0 {
		return fmt.Errorf("unexpected blob header %q", header)
	}
	dir := filepath.Dir(dest)
	// Replace the directory entry. Writing through an existing symlink or hard
	// link could alter a protected file, even when dest itself is in scope.
	f, err := os.CreateTemp(dir, ".snapshot-*")
	if err != nil {
		return err
	}
	temp := f.Name()
	defer func() {
		if err != nil {
			if rm := os.Remove(temp); rm != nil && !errors.Is(rm, os.ErrNotExist) {
				err = errors.Join(err, rm)
			}
		}
	}()
	if e.mode == "120000" {
		if err := f.Close(); err != nil {
			return err
		}
		var link strings.Builder
		if _, err := io.CopyN(&link, r, n); err != nil {
			return err
		}
		if err := os.Remove(temp); err != nil {
			return err
		}
		if err := os.Symlink(link.String(), temp); err != nil {
			return err
		}
	} else {
		mode := os.FileMode(0644)
		if e.mode == "100755" {
			mode = 0755
		}
		_, copyErr := io.CopyN(f, r, n)
		if err := errors.Join(copyErr, f.Chmod(mode), f.Close()); err != nil {
			return err
		}
	}
	if end, err := r.ReadByte(); err != nil || end != '\n' {
		return errors.New("incomplete Git blob")
	}
	return os.Rename(temp, dest)
}
