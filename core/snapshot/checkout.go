package snapshot

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

// CheckoutExport makes an independent, single-commit repository in an empty
// directory. Only objects reachable from the projected tree enter the sandbox.
func (r *Repo) CheckoutExport(ctx context.Context, id, dir string) error {
	tree, err := r.exportTree(ctx, id)
	if err != nil {
		return err
	}
	gitDir := filepath.Join(dir, ".git")
	local := func(args ...string) ([]byte, error) {
		return r.output(ctx, append([]string{"--git-dir=" + gitDir, "--work-tree=" + dir}, args...)...)
	}
	if _, err = local("init", "--template=", "--initial-branch=main", "--object-format=sha1"); err != nil {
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
