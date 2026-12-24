package snapshot

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/gitops"
)

// CaptureCheckout saves what goes with the folder of a checkout: the files, the commit that it is on and what is staged.
// The refs stay in the repository.
func (r *Repo) CaptureCheckout(ctx context.Context, name string) (Turn, error) {
	t, err := r.identify(ctx)
	if err != nil {
		return t, err
	}
	store, err := r.refStore(ctx, t.Format)
	if err != nil {
		return t, err
	}
	// The commit that holds what is staged brings the one before along.
	tree, err := r.ownGit(ctx, "write-tree")
	if err != nil {
		return t, err
	}
	if t.Staged, err = r.ownGit(ctx, "commit-tree", tree, "-p", t.Head, "-m", "staged"); err != nil {
		return t, err
	}
	if err := store.takeCommit(ctx, r.work, t.Staged, "refs/turn-heads/"+name); err != nil {
		return t, err
	}
	t.Tree, err = r.Snapshot(ctx)
	t.Excludes = r.Excludes()
	return t, err
}

func (r *Repo) ownGit(ctx context.Context, args ...string) (string, error) {
	cmd, err := gitops.ProjectCommand(ctx, r.work, args...)
	if err != nil {
		return "", err
	}
	cmd.Env = append(cmd.Env, "GIT_AUTHOR_NAME=Theora", "GIT_COMMITTER_NAME=Theora", "GIT_AUTHOR_EMAIL=theora@localhost", "GIT_COMMITTER_EMAIL=theora@localhost")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", gitops.CommandError(args, err, out)
	}
	return strings.TrimSpace(string(out)), nil
}

// CopyTurn takes over what another store keeps under a name, but for the refs of a turn.
func (r *Repo) CopyTurn(ctx context.Context, from, name string, t Turn) error {
	fetch := func(to *Repo, from, spec string) error {
		_, err := to.output(ctx, "fetch", "--quiet", r.uploadPack(), "--no-tags", "--no-recurse-submodules", "--no-write-fetch-head", "--update-shallow", "--", from, spec)
		return err
	}
	if err := fetch(r, from, "+refs/snapshots/"+name+":"+r.ref); err != nil || t.Staged == "" {
		return err
	}
	store, err := r.refStore(ctx, t.Format)
	if err != nil {
		return err
	}
	return fetch(store, HeadStore(from, t.Format), "+refs/turn-heads/"+name+":refs/turn-heads/"+strings.TrimPrefix(r.ref, "refs/snapshots/"))
}

// takeCommit takes a commit, with all that came before it, over from another repository.
func (r *Repo) takeCommit(ctx context.Context, from, commit, ref string) error {
	_, err := r.output(ctx, "fetch", "--quiet", r.uploadPack("uploadpack.allowAnySHA1InWant=true"), "--no-tags", "--no-recurse-submodules", "--no-write-fetch-head", "--update-shallow", "--", from, "+"+commit+":"+ref)
	return err
}

// KeepCommit keeps a commit of a repository with that object format under a ref.
func (r *Repo) KeepCommit(ctx context.Context, from, commit, ref, format string) error {
	store, err := r.refStore(ctx, format)
	if err != nil {
		return err
	}
	return store.takeCommit(ctx, from, commit, ref)
}

// HeadStore is where a store in dir keeps the commits of a project with that object format.
func HeadStore(dir, format string) string {
	if format == "sha256" {
		return filepath.Join(dir, "project.git")
	}
	return dir
}

// ReturnCheckout brings the commits of a checkout that a store keeps under a name back to the repository of a project,
// which may have dropped them.
func ReturnCheckout(ctx context.Context, project, store, name string, t Turn) error {
	args := []string{"-c", "maintenance.auto=false", "-c", "fetch.writeCommitGraph=false", "fetch", "--quiet", "--no-tags", "--no-recurse-submodules", "--no-write-fetch-head", "--", HeadStore(store, t.Format), "refs/turn-heads/" + name}
	cmd, err := gitops.ProjectCommand(ctx, project, args...)
	if err != nil {
		return err
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		return gitops.CommandError(args, err, out)
	}
	return nil
}
