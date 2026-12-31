package taskloop

import (
	"context"
	"errors"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/snapshot"
	"os"
	"path/filepath"
	"slices"
)

// Commit the merged comparison tree privately. The result commit uses its real parents,
// so this intermediate commit never appears in the target history.
func (r *run) comparison(ctx context.Context, h baseHeads) (string, []string, error) {
	dir := r.exportDir()
	for _, p := range h.parents() {
		// A new base commit is held to the same rule as the pinned one. The
		// current heads passed it when they were pinned or caught up.
		if p != r.heads.Local && p != r.heads.Remote {
			if err := refuseLFS(ctx, r.task.Repo, p); err != nil {
				return "", nil, err
			}
		}
		if err := r.git.fetch(ctx, dir, r.task.Repo, p); err != nil {
			return "", nil, err
		}
	}
	if h.Remote == "" {
		return h.Local, nil, r.checkParents(ctx, h.Local)
	}
	tree, paths, err := r.git.mergeTree(ctx, dir, "", h.Local, h.Remote)
	if err != nil {
		return "", nil, err
	}
	oid, err := r.git.commitTree(ctx, dir, tree, "Theora: base 비교", h.parents()...)
	if err == nil {
		err = r.checkParents(ctx, h.Local, h.Remote, oid)
	}
	return oid, paths, err
}

func (r *run) snapshotCommit(ctx context.Context, oid string, original string) (id string, err error) {
	dir, err := os.MkdirTemp(r.dir, "comparison-")
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, fileio.RemoveAll(dir)) }()
	if err = r.git.copyBase(ctx, dir, r.exportDir(), oid, true); err != nil {
		return "", err
	}
	if _, err = r.git.run(ctx, dir, nil, "checkout", "--detach", oid, "--"); err != nil {
		return "", err
	}
	if original != "" {
		if err = removeCopied(dir, r.localFiles); err != nil {
			return "", err
		}
		if err = r.store.AddLocalFiles(ctx, original, dir); err != nil {
			return "", err
		}
	}
	s, err := snapshot.Open(ctx, dir, r.storeDir(), r.ref+"-comparison", r.task.Exclude)
	if err != nil {
		return "", err
	}
	return s.Snapshot(ctx)
}

func (r *run) catchUp(ctx context.Context, h baseHeads) ([]string, error) {
	defer r.enterStage(atCatchUp, 0, "")()
	candidate, err := r.store.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	dir := r.exportDir()
	// Project all three inputs; an ignored or excluded file cannot create a
	// candidate conflict merely because the user's branch also tracks it.
	parent, paths, err := r.comparison(ctx, h)
	if err != nil {
		return nil, err
	}
	if _, err = r.git.run(ctx, dir, nil, "checkout", "--force", "--detach", parent, "--"); err != nil {
		return nil, err
	}
	if _, err = r.loadDefinition(ctx, parent, slices.Contains(paths, gate.Filename)); err != nil {
		return nil, err
	}
	// The export checkout now holds the new base and its ignore rules.
	r.store.SetExportBase(dir, r.localFiles)
	base, err := r.snapshotCommit(ctx, parent, r.base)
	if err != nil {
		return nil, err
	}
	old, _, err := r.store.CommitExport(ctx, r.base, r.parent, "Theora: 이전 기준")
	if err != nil {
		return nil, err
	}
	ours, _, err := r.store.CommitExport(ctx, candidate, r.parent, "Theora: 후보")
	if err != nil {
		return nil, err
	}
	theirs, _, err := r.store.CommitExport(ctx, base, parent, "Theora: 새 기준")
	if err != nil {
		return nil, err
	}
	tree, conflicts, err := r.git.mergeTree(ctx, dir, old, ours, theirs)
	if err != nil {
		return nil, err
	}
	merged, err := r.git.commitTree(ctx, dir, tree, "Theora: 따라잡기", parent)
	if err != nil {
		return nil, err
	}
	id, err := r.snapshotCommit(ctx, merged, "")
	if err != nil {
		return nil, err
	}
	full, err := r.store.MergeExport(ctx, candidate, id)
	if err != nil {
		return nil, err
	}
	paths = append(paths, conflicts...)
	slices.Sort(paths)
	r.conflicts, err = r.store.ExportPaths(ctx, id, slices.Compact(paths))
	if err != nil {
		return nil, err
	}
	r.base, r.parent, r.heads = base, parent, h
	r.gateConflict = slices.Contains(r.conflicts, gate.Filename)
	r.resolvedGate = nil
	record := r.checkoutRecord()
	record.Pending = full
	if err = r.opts.Store.SaveCheckout(r.task.ID, record); err != nil {
		return nil, err
	}
	return r.conflicts, r.applyCatchUp(ctx, full)
}

func (r *run) applyCatchUp(ctx context.Context, id string) error {
	if err := r.store.Restore(ctx, id); err != nil {
		return err
	}
	var err error
	r.current, err = r.store.Snapshot(ctx)
	if err != nil {
		return err
	}
	return r.opts.Store.SaveCheckout(r.task.ID, r.checkoutRecord())
}

func removeCopied(dir string, paths []string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, p := range paths {
		if err = root.RemoveAll(p); err != nil {
			return err
		}
	}
	return nil
}

func resolvedGate(dir string) (gate.Definition, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return gate.Definition{}, err
	}
	defer root.Close()
	info, err := root.Lstat(gate.Filename)
	if err != nil {
		return gate.Definition{}, err
	}
	if !info.Mode().IsRegular() {
		return gate.Definition{}, lang.Errorf("%s must be a regular file", filepath.Join(dir, gate.Filename))
	}
	data, err := root.ReadFile(gate.Filename)
	if err != nil {
		return gate.Definition{}, err
	}
	return gate.ParseDefinition(filepath.Join(dir, gate.Filename), data)
}
