package permission

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// SandboxPaths gives a sandbox for commands the rules cannot judge the same protection
// as the locked rules, as literal paths: every locked read denial, and the locked Git
// paths under repo. A pattern with a wildcard denies the folder above the wildcard.
// Missing paths are left out, since a sandbox protects what it can find.
func (r *Rules) SandboxPaths(repo string) (denyRead, denyWrite []string, err error) {
	seen := map[string]bool{}
	add := func(list *[]string, name string) {
		if _, err := os.Lstat(name); !errors.Is(err, fs.ErrNotExist) && !seen[folded(name)] {
			seen[folded(name)] = true
			*list = append(*list, name)
		}
	}
	for _, rule := range r.entries {
		if rule.Locked && rule.Action == "read" && rule.Effect == "deny" {
			add(&denyRead, literalRoot(Absolute("", r.profile, rule.Target)))
			if alias := r.lockPaths[rule.Target]; alias != "" {
				add(&denyRead, literalRoot(alias))
			}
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

func literalRoot(name string) string {
	parts := strings.Split(filepath.Clean(name), string(filepath.Separator))
	for i, part := range parts {
		if strings.Contains(part, "*") {
			return strings.Join(parts[:i], string(filepath.Separator))
		}
	}
	return filepath.Clean(name)
}
