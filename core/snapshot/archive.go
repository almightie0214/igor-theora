package snapshot

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
)

// Transient trees and commits may have no ref until their producing operation finishes.
func (r *Repo) lockObjects(ctx context.Context, exclusive bool) (func() error, error) {
	return fileio.LockFile(ctx, filepath.Join(filepath.Dir(r.dir), "objects.lock"), exclusive)
}

// HoldObjects protects an external Git writer until it has published its ref.
func (r *Repo) HoldObjects(ctx context.Context) (func() error, error) {
	return r.lockObjects(ctx, false)
}

func taskRepository(dir string) (*Repo, error) {
	if _, err := os.Lstat(dir); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return comparisonRepo(dir)
}
func (r *Repo) taskRefs(ctx context.Context, id string) ([]string, error) {
	out, err := r.output(ctx, "for-each-ref", "--format=%(refname)", "refs/theora/"+id+"/")
	return strings.Fields(string(out)), err
}

// BundleTask saves every snapshot, catch-up and result commit ref owned by this Task.
func BundleTask(ctx context.Context, dir, id, bundle string) error {
	r, err := taskRepository(dir)
	if err != nil || r == nil {
		return err
	}
	refs, err := r.taskRefs(ctx, id)
	if err != nil || len(refs) == 0 {
		return err
	}
	_, err = r.output(ctx, append([]string{"bundle", "create", bundle}, refs...)...)
	if err != nil {
		return err
	}
	_, err = r.output(ctx, "bundle", "verify", bundle)
	return err
}

func RemoveTaskRefs(ctx context.Context, dir, id string, deferPrune bool) (err error) {
	r, err := taskRepository(dir)
	if err != nil || r == nil {
		return err
	}
	release, err := r.lockObjects(ctx, true)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
	refs, err := r.taskRefs(ctx, id)
	if err != nil {
		return err
	}
	// Record the pending prune before deleting refs so an interrupted batch is retried.
	if err = os.Mkdir(r.pruneMarker(), 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	if len(refs) > 0 {
		var input strings.Builder
		for _, ref := range refs {
			fmt.Fprintf(&input, "delete %s\n", ref)
		}
		args := []string{"update-ref", "--stdin"}
		cmd := r.command(ctx, args...)
		cmd.Stdin = strings.NewReader(input.String())
		if out, err := cmd.CombinedOutput(); err != nil {
			return gitops.CommandError(args, err, out)
		}
	}
	if deferPrune {
		return nil
	}
	return r.pruneLocked(ctx)
}

func (r *Repo) pruneMarker() string { return filepath.Join(r.dir, "theora-prune-pending") }

func (r *Repo) pruneLocked(ctx context.Context) error {
	marker := r.pruneMarker()
	if _, err := os.Stat(marker); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	if _, err := r.output(ctx, "gc", "--prune=now"); err != nil {
		return err
	}
	return os.Remove(marker)
}

// PrunePending also finds a batch interrupted after its last ref deletion.
func PrunePending(ctx context.Context, projects string) error {
	info, err := os.Lstat(projects)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return &os.PathError{Op: "prune", Path: projects, Err: os.ErrInvalid}
	}
	entries, err := os.ReadDir(projects)
	if err != nil {
		return err
	}
	var errs []error
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return errors.Join(append(errs, err)...)
		}
		if entry.IsDir() {
			errs = append(errs, pruneProject(ctx, filepath.Join(projects, entry.Name(), "internal.git")))
		}
	}
	return errors.Join(errs...)
}
func pruneProject(ctx context.Context, dir string) (err error) {
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return &os.PathError{Op: "prune", Path: dir, Err: os.ErrInvalid}
	}
	candidate := Repo{dir: dir}
	if _, err = os.Stat(candidate.pruneMarker()); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	r, err := comparisonRepo(dir)
	if err != nil {
		return err
	}
	release, err := r.lockObjects(ctx, true)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
	return r.pruneLocked(ctx)
}
func RestoreTaskRefs(ctx context.Context, dir, id, bundle string) (err error) {
	r, err := comparisonRepo(dir)
	if err != nil {
		return err
	}
	release, err := r.HoldObjects(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
	prefix := "refs/theora/" + id + "/"
	heads, err := r.output(ctx, "bundle", "list-heads", bundle)
	if err != nil {
		return err
	}
	lines := strings.Fields(string(heads))
	if len(lines) == 0 || len(lines)%2 != 0 {
		return lang.Errorf("빈 git bundle 또는 잘못된 ref")
	}
	args := []string{"-c", "protocol.file.allow=always", "fetch", "--quiet", "--atomic", "--no-tags", "--no-write-fetch-head", "--", bundle}
	for i := 1; i < len(lines); i += 2 {
		ref := lines[i]
		if !strings.HasPrefix(ref, prefix) {
			return lang.Errorf("다른 Task의 ref: %q", ref)
		}
		args = append(args, ref+":"+ref)
	}
	_, err = r.output(ctx, args...)
	return err
}
