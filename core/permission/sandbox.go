package permission

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// SandboxPaths gives the sandbox the same protection
// as the locked rules, as literal paths: every locked read denial, and the locked Git
// paths under repo. A folder lock (/**) denies the folder.
// Missing paths are left out, since a sandbox protects what it can find.
func (r *Rules) SandboxPaths(repo string) (denyRead, denyWrite []string, err error) {
	seen := map[string]bool{}
	add := func(list *[]string, name string) {
		if _, err := os.Lstat(name); !errors.Is(err, fs.ErrNotExist) && !seen[folded(name)] {
			seen[folded(name)] = true
			*list = append(*list, name)
		}
	}
	for _, path := range r.LockedReadPaths() {
		add(&denyRead, path)
	}
	// Every locked read denial also has a locked write denial.
	for _, path := range denyRead {
		if within(repo, path) {
			denyWrite = append(denyWrite, path)
		}
	}
	err = filepath.WalkDir(filepath.Join(repo, ".git"), func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && entry.Name() == "objects" {
			return filepath.SkipDir
		}
		d := r.Decide(repo, "auto", "write", name)
		if d.Effect != "ask" || d.Rule == nil || !d.Rule.Locked {
			return nil
		}
		// ponytail: a sandbox cannot protect a folder entry without its contents, so the
		// repository's own .git folder stays writable for Git; folders under a /** lock are denied whole.
		if !entry.IsDir() || strings.HasSuffix(d.Rule.Target, "/**") {
			add(&denyWrite, name)
			if entry.IsDir() {
				return filepath.SkipDir
			}
		}
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return denyRead, denyWrite, err
}

// LockedReadPaths includes future secrets as well as their existing physical aliases.
func (r *Rules) LockedReadPaths() []string {
	var paths []string
	for _, rule := range r.entries {
		if rule.Locked && rule.Action == "read" && rule.Effect == "deny" {
			paths = append(paths, folder(Absolute("", r.profile, rule.Target)))
			if alias := r.lockPaths[rule.Target]; alias != "" {
				paths = append(paths, folder(alias))
			}
		}
	}
	return paths
}

func folder(name string) string {
	return strings.TrimSuffix(filepath.Clean(name), string(filepath.Separator)+"**")
}
