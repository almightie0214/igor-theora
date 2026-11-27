package codegraph

import (
	"os"
	"path/filepath"
	"slices"
)

// depBoundary is the real root together with the verified prepared directories. It owns every decision
// whether a dependency path may be read: a prepared link may stand where a real node_modules directory is
// required, and a path whose final target lies inside a prepared Target is never a forbidden project path.
type depBoundary struct {
	realRoot string
	prepared []PreparedDir // Rel clean slash path, Target its real absolute path
}

// newDepBoundary keeps the prepared directories whose Rel inside absRoot is a link resolving to Target.
func newDepBoundary(absRoot, realRoot string, prepared []PreparedDir) depBoundary {
	b := depBoundary{realRoot: realRoot}
	for _, p := range prepared {
		rel := cleanSlashPath(p.Rel)
		if isInvalidRelFile(rel) || hasForbiddenRelSegment(rel) {
			continue
		}
		target, err := filepath.EvalSymlinks(p.Target)
		if err != nil {
			continue
		}
		link := filepath.Join(absRoot, filepath.FromSlash(rel))
		info, err := os.Lstat(link)
		if err != nil || !isLinkMode(info.Mode()) {
			continue
		}
		if resolved, err := resolveLinkTarget(link); err == nil && sameDir(resolved, target) {
			b.prepared = append(b.prepared, PreparedDir{Rel: rel, Target: target})
		}
	}
	return b
}

// isPreparedLink reports whether rel is a verified prepared link.
func (b depBoundary) isPreparedLink(rel string) bool {
	return slices.ContainsFunc(b.prepared, func(p PreparedDir) bool { return p.Rel == rel })
}

// forbidden is the project boundary for a resolved dependency path; only a prepared Target is exempt.
func (b depBoundary) forbidden(resolved string) bool {
	inPrepared := slices.ContainsFunc(b.prepared, func(p PreparedDir) bool { return withinDir(p.Target, resolved) })
	return !inPrepared && isForbiddenProjectPath(b.realRoot, resolved)
}

func (b depBoundary) targets() []string {
	var out []string
	for _, p := range b.prepared {
		out = append(out, p.Target)
	}
	return out
}

// withinDir compares by path segment, so a sibling sharing a name prefix is outside.
func withinDir(dir, p string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && filepath.IsLocal(rel)
}

func sameDir(a, b string) bool {
	rel, err := filepath.Rel(a, b)
	return err == nil && rel == "."
}
