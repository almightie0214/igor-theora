package taskloop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/fileio"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/snapshot"
)

// Commit the merged comparison tree privately. Landing uses its real parents,
// so this intermediate commit never appears in the target history.
func (r *run) comparison(ctx context.Context, h baseHeads) (string, []string, error) {
	dir := r.exportDir()
	for _, p := range h.parents() {
		if err := r.git.fetch(ctx, dir, r.task.Repo, p); err != nil {
			return "", nil, err
		}
	}
	if h.Remote == "" {
		return h.Local, nil, nil
	}
	tree, paths, err := r.git.mergeTree(ctx, dir, "", h.Local, h.Remote)
	if err != nil {
		return "", nil, err
	}
	oid, err := r.git.commitTree(ctx, dir, tree, "Theora: base 비교", h.parents()...)
	return oid, paths, err
}

func (r *run) snapshotCommit(ctx context.Context, oid string, original string) (id string, err error) {
	dir, err := os.MkdirTemp(r.dir, "comparison-")
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, fileio.RemoveAll(dir)) }()
	if err = r.git.copyBase(ctx, dir, r.exportDir(), oid); err != nil {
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
	defer r.enterStage("따라잡기", 0, "")()
	r.cancelBaseline()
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
	parent, generated, err := r.catchDefinition(ctx, parent, h, paths)
	if err != nil {
		return nil, err
	}
	// The export checkout now holds the new base and its ignore rules.
	r.store.SetExportBase(dir, r.localFiles)
	base, err := r.snapshotCommit(ctx, parent, r.base)
	if err != nil {
		return nil, err
	}
	old, err := r.store.Land(ctx, r.base, dir, r.parent, "Theora: 이전 기준")
	if err != nil {
		return nil, err
	}
	ours, err := r.store.Land(ctx, candidate, dir, r.parent, "Theora: 후보")
	if err != nil {
		return nil, err
	}
	theirs, err := r.store.Land(ctx, base, dir, parent, "Theora: 새 기준")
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
	r.baseline = nil
	r.base, r.parent, r.heads, r.generated = base, parent, h, generated
	r.gateConflict = slices.Contains(r.conflicts, gate.Filename)
	r.resolvedGate = nil
	return r.conflicts, r.pinCatchUp(ctx, full)
}

func (r *run) pinCatchUp(ctx context.Context, full string) error {
	record := r.checkoutRecord()
	record.Pending = full
	if err := r.opts.Store.SaveCheckout(r.task.ID, record, nil); err != nil {
		return err
	}
	if err := r.applyCatchUp(ctx, full); err != nil {
		return err
	}
	r.startBaseline()
	return nil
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
	return r.opts.Store.SaveCheckout(r.task.ID, r.checkoutRecord(), nil)
}

func (r *run) catchDefinition(ctx context.Context, parent string, h baseHeads, conflicts []string) (string, bool, error) {
	dir := r.exportDir()
	entry, err := r.git.value(ctx, dir, "ls-tree", parent, "--", gate.Filename)
	if err != nil {
		return "", false, err
	}
	if entry != "" {
		if slices.Contains(conflicts, gate.Filename) {
			return parent, false, nil
		}
		if !strings.HasPrefix(entry, "100") {
			return "", false, fmt.Errorf("%s:%s must be a regular file", parent[:7], gate.Filename)
		}
		data, err := r.git.run(ctx, dir, nil, "cat-file", "blob", parent+":"+gate.Filename)
		if err == nil {
			r.definition, err = gate.ParseDefinition(parent[:7]+":"+gate.Filename, data)
		}
		return parent, false, err
	}
	if !r.generated {
		base, err := r.snapshotCommit(ctx, parent, r.base)
		if err != nil {
			return "", false, err
		}
		r.definition, err = gate.Generate(ctx, r.work, base, r.gateDeps("gate 정의 확인", "정의 확인"))
		if err != nil {
			return "", false, err
		}
	}
	data, err := json.MarshalIndent(r.definition, "", "  ")
	if err != nil {
		return "", false, err
	}
	if err = os.WriteFile(filepath.Join(dir, gate.Filename), append(data, '\n'), 0600); err != nil {
		return "", false, err
	}
	if _, err = r.git.run(ctx, dir, nil, "add", "-f", "--", gate.Filename); err != nil {
		return "", false, err
	}
	tree, err := r.git.value(ctx, dir, "write-tree")
	if err != nil {
		return "", false, err
	}
	oid, err := r.git.commitTree(ctx, dir, tree, "Theora: gate 정의 생성", h.parents()...)
	if err == nil {
		_, err = r.git.run(ctx, dir, nil, "checkout", "--detach", oid, "--")
	}
	return oid, true, err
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
		return gate.Definition{}, fmt.Errorf("%s must be a regular file", filepath.Join(dir, gate.Filename))
	}
	data, err := root.ReadFile(gate.Filename)
	if err != nil {
		return gate.Definition{}, err
	}
	return gate.ParseDefinition(filepath.Join(dir, gate.Filename), data)
}
