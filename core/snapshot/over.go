package snapshot

import (
	"context"
	"maps"
	"path"
	"slices"
	"strings"
)

// Take writes some files of a snapshot into an empty folder, under the names that they are asked for by. It leaves out those
// that the snapshot does not hold.
func (r *Repo) Take(ctx context.Context, id string, names []string, dir string) error {
	files, err := r.tree(ctx, id)
	if err != nil {
		return err
	}
	there, some := byKey(files), map[string]entry{}
	for _, name := range names {
		if was, ok := there[pathKey(name)]; ok {
			some[name] = files[was]
		}
	}
	dest := *r
	dest.work, dest.excludes, dest.held = dir, nil, nil
	return dest.restoreTree(ctx, some)
}

func byKey(files map[string]entry) map[string]string {
	names := make(map[string]string, len(files))
	for name := range files {
		names[pathKey(name)] = name
	}
	return names
}

// Over gives the tree of a snapshot without the files of gone, but with those of another snapshot. Nothing else gives way to
// them: what Git ignores is not in any commit. A file that stays or only changes keeps the name that it has on the disk, which
// may differ in case from the one that Git knows.
func (r *Repo) Over(ctx context.Context, id string, gone []string, other string) (string, error) {
	files, err := r.tree(ctx, id)
	if err != nil {
		return "", err
	}
	come, err := r.tree(ctx, other)
	if err != nil {
		return "", err
	}
	there, went := byKey(files), map[string]bool{}
	for _, name := range gone {
		went[name] = true
		delete(files, there[pathKey(name)])
	}
	folders := folderNames{}
	added := map[string]entry{}
	for name, e := range come {
		was := there[pathKey(name)]
		if _, stays := files[was]; stays {
			return "", inTheWay(name, was)
		}
		if went[name] {
			folders.see(was)
			name = was
		}
		added[name] = e
	}
	for name := range files {
		folders.see(name)
	}
	folders.rename(gone, added)
	for name := range added {
		if folders[pathKey(name)] != "" {
			return "", inTheWay(name, name)
		}
		for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
			if _, stays := files[there[pathKey(dir)]]; stays {
				return "", inTheWay(name, there[pathKey(dir)])
			}
		}
	}
	all := make(map[string]entry, len(files)+len(added))
	for _, part := range []map[string]entry{files, added} {
		for name, e := range part {
			all[folders.spell(name)] = e
		}
	}
	return r.writeTree(ctx, all)
}

// folderNames gives by the pathKey of a folder how the last part of its name is spelled.
type folderNames map[string]string

func (f folderNames) see(name string) {
	for dir := path.Dir(name); dir != "." && f[pathKey(dir)] == ""; dir = path.Dir(dir) {
		f[pathKey(dir)] = path.Base(dir)
	}
}

// rename takes a new spelling for a folder that files leave under the old one.
func (f folderNames) rename(gone []string, added map[string]entry) {
	left := map[string]bool{}
	for _, name := range gone {
		for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
			left[dir], left[pathKey(dir)+"/"] = true, true
		}
	}
	for _, name := range slices.Sorted(maps.Keys(added)) {
		for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
			if left[pathKey(dir)+"/"] && !left[dir] {
				f[pathKey(dir)] = path.Base(dir)
			}
		}
		f.see(name)
	}
}

func (f folderNames) spell(name string) string {
	var key, as string
	for {
		part, rest, ok := strings.Cut(name, "/")
		if !ok {
			return path.Join(as, name)
		}
		key, name = path.Join(key, pathKey(part)), rest
		if known := f[key]; known != "" {
			part = known
		}
		as = path.Join(as, part)
	}
}
