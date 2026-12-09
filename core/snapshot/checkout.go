package snapshot

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

// CheckoutExport writes one snapshot's export files to a single-commit checkout.
func (r *Repo) CheckoutExport(ctx context.Context, id, dir string) (err error) {
	release, err := r.HoldObjects(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
	tree, err := r.exportTree(ctx, id)
	if err != nil {
		return err
	}
	return r.checkoutTree(ctx, tree, dir)
}

// CheckoutChanges overlays only the piece's changed export files onto base.
func (r *Repo) CheckoutChanges(ctx context.Context, base, start, end, dir string) (err error) {
	release, err := r.HoldObjects(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
	if base == start {
		return r.CheckoutExport(ctx, end, dir)
	}
	files, err := r.exportFiles(ctx, base)
	if err != nil {
		return err
	}
	before, err := r.exportFiles(ctx, start)
	if err != nil {
		return err
	}
	changes, err := r.exportFiles(ctx, end)
	if err != nil {
		return err
	}
	for name, old := range before {
		if current, exists := changes[name]; !exists {
			delete(files, name)
		} else if current == old {
			delete(changes, name)
		}
	}
	tree, err := r.writeTree(ctx, files, changes)
	if err != nil {
		return err
	}
	return r.checkoutTree(ctx, tree, dir)
}

func (r *Repo) checkoutTree(ctx context.Context, tree, dir string) error {
	gitDir := filepath.Join(dir, ".git")
	local := func(args ...string) ([]byte, error) {
		return r.output(ctx, append([]string{"--git-dir=" + gitDir, "--work-tree=" + dir}, args...)...)
	}
	if _, err := local("init", "--template=", "--initial-branch=main", "--object-format=sha1"); err != nil {
		return err
	}
	// Create even temporary pack files in the checkout so they inherit its ACL.
	// Only this host process reads snapshot objects; no alternate is recorded.
	objects := filepath.Join(gitDir, "objects")
	source := filepath.ToSlash(filepath.Join(r.dir, "objects"))
	pack := r.command(ctx, "pack-objects", "--revs", "--window=0", filepath.Join(objects, "pack", "pack"))
	pack.Env = append(slices.Clip(pack.Env), "GIT_OBJECT_DIRECTORY="+objects, `GIT_ALTERNATE_OBJECT_DIRECTORIES="`+quotePath.Replace(source)+`"`)
	pack.Stdin = strings.NewReader(tree + "\n")
	if out, err := pack.CombinedOutput(); err != nil {
		return fmt.Errorf("pack export tree: %w: %s", err, out)
	}
	commit, err := local("-c", "user.name=Theora", "-c", "user.email=theora@localhost", "commit-tree", tree, "-m", "snapshot")
	if err != nil {
		return err
	}
	_, err = local("-c", "core.symlinks=true", "reset", "--hard", strings.TrimSpace(string(commit)))
	return err
}
