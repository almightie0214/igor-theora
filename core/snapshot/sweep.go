package snapshot

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
)

// Sweep removes abandoned Git initialization and index directories. Writers of
// both hold a shared lock until their temporary objects and indexes are published.
func Sweep(ctx context.Context, projects string) error {
	entries, err := os.ReadDir(projects)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var errs []error
	for _, entry := range entries {
		if entry.IsDir() {
			errs = append(errs, sweepProject(ctx, filepath.Join(projects, entry.Name())))
		}
	}
	return errors.Join(errs...)
}
func sweepProject(ctx context.Context, project string) (err error) {
	repo := Repo{dir: filepath.Join(project, "internal.git")}
	// Most projects have nothing pending. Avoid creating a lock or waiting on an active writer.
	var pending []string
	for _, scan := range []struct{ dir, prefix string }{{project, ".snapshot-"}, {repo.dir, "index-"}} {
		info, e := os.Lstat(scan.dir)
		if errors.Is(e, os.ErrNotExist) {
			continue
		}
		if e != nil {
			return e
		}
		if !info.IsDir() {
			return &os.PathError{Op: "scan", Path: scan.dir, Err: os.ErrInvalid}
		}
		entries, e := os.ReadDir(scan.dir)
		if e != nil {
			return e
		}
		for _, entry := range entries {
			if entry.IsDir() && strings.HasPrefix(entry.Name(), scan.prefix) {
				pending = append(pending, filepath.Join(scan.dir, entry.Name()))
			}
		}
	}
	if len(pending) == 0 {
		return nil
	}
	release, err := repo.lockObjects(ctx, true)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
	for _, dir := range pending {
		err = errors.Join(err, fileio.RemoveAll(dir))
	}
	return err
}
