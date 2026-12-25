package snapshot

import (
	"context"
	"errors"
	"maps"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
)

// Changed names the files of a folder that are not as they were read or written, none when it is what is staged. The caller
// has to read the folder again.
type Changed struct{ Names []string }

func (c Changed) Error() string { return c.Unwrap().Error() }

func (c Changed) Unwrap() error {
	if len(c.Names) == 0 {
		return lang.Errorf("그동안 스테이지가 바뀜")
	}
	return lang.Errorf("그동안 바뀐 파일: %s", strings.Join(c.Names[:min(len(c.Names), 10)], ", "))
}

// gone gives a Changed for a file that is not there any more.
func gone(name string, err error) error {
	if errors.Is(err, os.ErrNotExist) {
		return Changed{[]string{name}}
	}
	return err
}

// Same gives a Changed with the files in which two snapshots differ.
func (r *Repo) Same(ctx context.Context, a, b string) error {
	if a == b {
		return nil
	}
	one, err := r.tree(ctx, a)
	if err != nil {
		return err
	}
	other, err := r.tree(ctx, b)
	if err != nil {
		return err
	}
	return same(one, other)
}

func same(one, other map[string]entry) error {
	var c Changed
	for name, e := range one {
		if other[name] != e {
			c.Names = append(c.Names, name)
		}
	}
	for name := range other {
		if _, ok := one[name]; !ok {
			c.Names = append(c.Names, name)
		}
	}
	if len(c.Names) == 0 {
		return nil
	}
	slices.Sort(c.Names)
	return c
}

// Transition writes only entries that still have their expected preimage.
// Recovery runs in reverse and leaves later human edits untouched.
func (r *Repo) Transition(ctx context.Context, from, to string, recovery bool) error {
	old, err := r.tree(ctx, from)
	if err != nil {
		return err
	}
	next, err := r.tree(ctx, to)
	if err != nil {
		return err
	}
	inv, err := r.scan(ctx, nil)
	if err != nil {
		return err
	}
	if !recovery {
		if err := same(inv.files, old); err != nil {
			return err
		}
	}
	target := maps.Clone(inv.files)
	names := maps.Clone(old)
	maps.Copy(names, next)
	for name := range names {
		if old[name] == next[name] || inv.files[name] == next[name] {
			continue
		}
		// A later edit during recovery belongs to the user.
		if inv.files[name] != old[name] {
			continue
		}
		if r.Excluded(name) {
			return errors.New("checkout would overwrite a protected path: " + name)
		}
		if e, ok := next[name]; ok {
			target[name] = e
		} else {
			delete(target, name)
			inv.remove = append(inv.remove, name)
		}
	}
	inv.keepUntouchedDirectories()
	if err = r.restoreDirectories(inv, target); err != nil {
		return err
	}
	return r.restoreFiles(ctx, inv.files, target)
}

func (inv *inventory) keepUntouchedDirectories() {
	// Keep empty directories outside the transition.
	removable := map[string]bool{}
	for _, name := range inv.remove {
		for p := path.Dir(name); p != "."; p = path.Dir(p) {
			removable[p] = true
		}
	}
	for _, dir := range inv.dirs {
		if !removable[dir] {
			inv.protected = append(inv.protected, dir+"/.")
		}
	}
	slices.Sort(inv.remove)
}

// Without gives the tree of a snapshot with what changed between two others taken back. It names the files that changed
// again since, and then gives none.
func (r *Repo) Without(ctx context.Context, now, from, to string) (tree string, changed []string, err error) {
	var list [3]map[string]entry
	for i, id := range []string{now, from, to} {
		if list[i], err = r.tree(ctx, id); err != nil {
			return "", nil, err
		}
	}
	files, names := maps.Clone(list[0]), maps.Clone(list[1])
	maps.Copy(names, list[2])
	for name := range names {
		was, before := list[1][name], list[2][name]
		if was == before {
			continue
		}
		if files[name] != was {
			changed = append(changed, name)
		} else if before != (entry{}) {
			files[name] = before
		} else {
			delete(files, name)
		}
	}
	if len(changed) > 0 {
		slices.Sort(changed)
		return "", changed, nil
	}
	tree, err = r.writeTree(ctx, files)
	return tree, nil, err
}
