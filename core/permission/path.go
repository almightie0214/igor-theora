package permission

import (
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/gitops"
)

func folded(p string) string { return strings.ToLower(filepath.ToSlash(filepath.Clean(p))) }

func absolute(project, profile, name string) string {
	name = filepath.FromSlash(name)
	if name == "~" {
		return profile
	}
	if rest, found := strings.CutPrefix(name, "~"+string(filepath.Separator)); found {
		return filepath.Join(profile, rest)
	}
	if filepath.IsAbs(name) {
		return filepath.Clean(name)
	}
	return filepath.Join(project, name)
}

// Resolve the nearest existing parent for a path that a write would create.
func physical(name string) (string, error) {
	actual, err := gitops.PhysicalPath(name)
	if !errors.Is(err, os.ErrNotExist) {
		return actual, err
	}
	if _, linkErr := os.Lstat(name); linkErr == nil {
		return "", err
	}
	parent := filepath.Dir(name)
	if parent == name {
		return "", err
	}
	p, err := physical(parent)
	return filepath.Join(p, filepath.Base(name)), err
}

func redirectPath(project, dir, target string) (string, bool) {
	dir, _ = uncName(dir)
	if !normalPath(dir) || !normalPath(target) {
		return "", false
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(project, dir)
	}
	return filepath.Join(dir, target), true
}

// UNC names are checked lexically, without opening a network share for a decision.
func uncName(name string) (string, bool) {
	p := filepath.ToSlash(name)
	switch {
	case strings.HasPrefix(strings.ToLower(p), "//?/unc/"), strings.HasPrefix(strings.ToLower(p), "//./unc/"):
		return filepath.FromSlash("//" + p[8:]), true
	case strings.HasPrefix(p, "//") && !strings.HasPrefix(p, "//?/") && !strings.HasPrefix(p, "//./"):
		return name, true
	}
	return name, false
}

func (r *Rules) fileRequest(q request) (request, bool) {
	name, unc := uncName(q.target)
	if !normalPath(name) {
		return q, false
	}
	q.target = absolute(q.project, r.profile, name)
	q.actual = q.target
	if !unc {
		var err error
		q.actual, err = physical(q.target)
		if err != nil {
			return q, false
		}
		_, unc = uncName(q.actual)
	}
	if unc || remoteVolume(q.actual) {
		q.reason = "UNC 경로"
	}
	return q, true
}

// Device names, streams and drive-relative paths have a meaning outside the
// normal Win32 file namespace, where glob and containment rules apply.
func normalPath(name string) bool {
	p := filepath.ToSlash(name)
	if strings.HasPrefix(p, "//?") || strings.HasPrefix(p, "//.") {
		return false
	}
	if strings.HasPrefix(p, "/") && !filepath.IsAbs(name) {
		return false
	}
	if filepath.VolumeName(name) != "" && !filepath.IsAbs(name) {
		return false
	}
	rest := strings.TrimPrefix(filepath.Clean(name), filepath.VolumeName(filepath.Clean(name)))
	if strings.ContainsRune(rest, ':') {
		return false
	}
	for part := range strings.SplitSeq(filepath.ToSlash(rest), "/") {
		if part != "" && part != ".." && part != "." && (!filepath.IsLocal(part) || strings.TrimRight(part, " .") != part) {
			return false
		}
	}
	return true
}

// A ** component consumes zero or more components. In intersection checks
// a protected directory can supply any suffix after its own path.
func matchPath(pattern, target string, subtree bool) bool {
	pattern, target = folded(pattern), folded(target)
	if !subtree {
		base, tree := strings.CutSuffix(pattern, "/**")
		if !strings.Contains(base, "*") {
			return base == target || tree && strings.HasPrefix(target, base+"/")
		}
	}
	globs := strings.Split(pattern, "/")
	names := strings.Split(target, "/")
	states := make([]bool, len(names)+1)
	states[0] = true
	for _, g := range globs {
		if subtree && states[len(names)] {
			return true
		}
		next := make([]bool, len(states))
		if g == "**" {
			copy(next, states)
			for j := range names {
				next[j+1] = next[j+1] || next[j]
			}
		} else {
			for j, n := range names {
				if states[j] {
					next[j+1] = matchComponent(g, n)
				}
			}
		}
		states = next
	}
	return states[len(names)]
}

// Only * and ** are special in permission patterns.
var literal = strings.NewReplacer("[", "\\[", "?", "\\?")

func matchComponent(glob, name string) bool {
	ok, _ := path.Match(literal.Replace(glob), name)
	return ok
}

func (r *Rules) fileMatches(rule Rule, q request) bool {
	glob := absolute(q.project, r.profile, rule.Target)
	if alias := r.lockPaths[rule.Target]; rule.Locked && alias != "" && matchPath(alias, q.actual, false) {
		return true
	}
	// Follow links for grants. Restrictions also apply to the visible name.
	return matchPath(glob, q.actual, false) || rule.Effect != "allow" && q.target != q.actual && matchPath(glob, q.target, false)
}

func (r *Rules) conflict(lock, rule Rule) bool {
	if lock.Action != rule.Action || lock.Effect == rule.Effect {
		return false
	}
	if lock.Action == "theora" {
		return rule.Target == "*" || rule.Target == lock.Target
	}
	if strings.HasPrefix(lock.Target, "**/") {
		// Git path locks ask inside broader grants; decide applies the lock first.
		return false
	}
	pattern := absolute(rule.Project, r.profile, rule.Target)
	if !filepath.IsAbs(pattern) {
		// A global relative rule uses the selected project's path at decision time.
		return folded(pattern) == "**"
	}
	intersects := func(name string) bool {
		root, tree := strings.CutSuffix(folded(name), "/**")
		return matchPath(pattern, root, tree)
	}
	return intersects(absolute(rule.Project, r.profile, lock.Target)) || r.lockPaths[lock.Target] != "" && intersects(r.lockPaths[lock.Target])
}
