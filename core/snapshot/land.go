package snapshot

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
)

// Land commits a tree of CommitExport in the private base copy and keeps the
// commit in the store. ident holds the GIT_AUTHOR_* and GIT_COMMITTER_*
// names and emails the user's Git gives in the target repository. The caller
// brings the commit into that repository.
func (r *Repo) Land(ctx context.Context, tree, message string, ident []string, parents ...string) (commit string, err error) {
	release, err := r.HoldObjects(ctx)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, release()) }()
	oid, err := r.commitInBase(ctx, tree, message, ident, parents)
	// Snapshots use SHA-1. The private base copy also retains the original
	// native commit when the target uses SHA-256.
	if err != nil || len(oid) != 40 {
		return oid, err
	}
	_, err = r.output(ctx, "fetch", "--quiet", gitops.UploadPack(r.git), "--no-tags", "--no-write-fetch-head", "--", r.ignoreDir, oid+":"+r.ref+"-landings/"+oid)
	return oid, err
}

// CommitExport writes a Theora commit of a snapshot's export set in the
// private base copy. Catch-up compares such commits; none reaches a user branch.
// Until Land, the commit is what keeps the tree of a candidate under review: an
// archive takes only what refs name.
func (r *Repo) CommitExport(ctx context.Context, id, base, message string) (commit, tree string, err error) {
	tree, err = r.landingTree(ctx, id, base)
	if err != nil {
		return "", "", err
	}
	commit, err = r.commitInBase(ctx, tree, message, []string{"GIT_AUTHOR_NAME=Theora", "GIT_COMMITTER_NAME=Theora", "GIT_AUTHOR_EMAIL=theora@localhost", "GIT_COMMITTER_EMAIL=theora@localhost"}, []string{base})
	return commit, tree, err
}

// commitInBase commits a tree that the private base copy holds.
func (r *Repo) commitInBase(ctx context.Context, tree, message string, ident, parents []string) (string, error) {
	args := []string{"commit-tree", tree, "-m", message}
	for _, p := range parents {
		args = append(args, "-p", p)
	}
	run := func(args ...string) (string, error) {
		cmd := r.baseCommand(ctx, args...)
		cmd.Env = slices.Concat(r.env, ident, []string{"GIT_ATTR_SOURCE=" + gitops.EmptyTree(tree)})
		out, err := cmd.Output()
		if e, ok := errors.AsType[*exec.ExitError](err); ok {
			return "", gitops.CommandError(args, err, e.Stderr)
		}
		return strings.TrimSpace(string(out)), err
	}
	oid, err := run(args...)
	if err != nil {
		return "", err
	}
	_, err = run("update-ref", "refs/theora/landing", oid)
	return oid, err
}

// landingTree writes a snapshot's export set into the private base copy as it
// goes on the base commit, by the way "git add" takes files.
func (r *Repo) landingTree(ctx context.Context, id, base string) (tree string, err error) {
	release, err := r.HoldObjects(ctx)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, release()) }()
	if r.ignoreDir == "" {
		return "", errors.New("export base is not set")
	}
	tmp, err := os.MkdirTemp(filepath.Dir(r.ignoreDir), "landing-")
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, fileio.RemoveAll(tmp)) }()
	work := filepath.Join(tmp, "tree")
	if err = os.Mkdir(work, 0700); err != nil {
		return "", err
	}
	files, err := r.exportFiles(ctx, id)
	if err != nil {
		return "", err
	}
	if err = r.Materialize(ctx, id, work, true); err != nil {
		return "", err
	}
	git := *r
	git.env = slices.DeleteFunc(slices.Clone(r.env), func(v string) bool {
		return strings.HasPrefix(v, "GIT_DIR=") || strings.HasPrefix(v, "GIT_ATTR_SOURCE=")
	})
	git.env = append(git.env, "GIT_INDEX_FILE="+filepath.Join(tmp, "index"), "GIT_TERMINAL_PROMPT=0")
	run := func(input string, args ...string) (string, error) {
		cmd := git.command(ctx, args...)
		cmd.Dir, cmd.Stdin = work, strings.NewReader(input)
		out, err := cmd.Output()
		if e, ok := errors.AsType[*exec.ExitError](err); ok {
			return "", gitops.CommandError(args, err, e.Stderr)
		}
		return strings.TrimSpace(string(out)), err
	}
	flags := []string{"--git-dir=" + filepath.Join(r.ignoreDir, ".git"), "--work-tree=" + work, "-c", "core.autocrlf=false"}
	flags = append(flags, "-c", fmt.Sprintf("core.filemode=%t", runtime.GOOS != "windows"))
	local := func(input string, args ...string) (string, error) {
		return run(input, append(slices.Clip(flags), args...)...)
	}
	git.env = append(git.env, "GIT_ATTR_SOURCE="+gitops.EmptyTree(base))
	return addTree(local, files, base)
}

func addTree(local func(input string, args ...string) (string, error), files map[string]entry, base string) (string, error) {
	// The base index supplies executable bits on Windows.
	if _, err := local("", "read-tree", base); err != nil {
		return "", err
	}
	index, err := local("", "ls-files", "--stage", "-z")
	if err != nil {
		return "", err
	}
	var gone strings.Builder
	links := make(map[string]string)
	for record := range strings.SplitSeq(index, "\x00") {
		head, name, _ := strings.Cut(record, "\t")
		if strings.HasPrefix(head, "160000 ") {
			links[name] = strings.Fields(head)[1]
		} else if _, ok := files[name]; !ok && name != "" {
			gone.WriteString(name + "\x00")
		}
	}
	// Git finds a file under the name that it had before on a disk that ignores case, and would keep both.
	if _, err := local(gone.String(), "update-index", "--force-remove", "-z", "--stdin"); err != nil {
		return "", err
	}
	if _, err := local("", "add", "-f", "-A", "--", "."); err != nil {
		return "", err
	}
	// A gitlink has no snapshot files. Keep its exact index entry even
	// when the exported directory contains no submodule checkout.
	for name, commit := range links {
		if _, err = local("", "update-index", "--add", "--cacheinfo", "160000", commit, name); err != nil {
			return "", err
		}
	}
	return local("", "write-tree")
}

// MergeExport overlays a projected merge onto the full candidate snapshot.
func (r *Repo) MergeExport(ctx context.Context, candidate, merged string) (result string, err error) {
	release, err := r.HoldObjects(ctx)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, release()) }()
	r = r.ForRun() // the candidate tree is listed once for both uses below
	files, err := r.tree(ctx, candidate)
	if err != nil {
		return "", err
	}
	old, err := r.exportFiles(ctx, candidate)
	if err != nil {
		return "", err
	}
	next, err := r.exportFiles(ctx, merged)
	if err != nil {
		return "", err
	}
	for name := range old {
		delete(files, name)
	}
	maps.Copy(files, next)
	tree, err := r.writeTree(ctx, files)
	if err != nil {
		return "", err
	}
	out, err := r.output(ctx, "-c", "user.name=Theora", "-c", "user.email=theora@localhost", "commit-tree", tree, "-p", candidate, "-m", "Theora: 따라잡기")
	if err != nil {
		return "", err
	}
	id := strings.TrimSpace(string(out))
	_, err = r.output(ctx, "update-ref", r.ref+"-catchup", id)
	return id, err
}

// ExportPaths retains conflicts visible to the gate in the projected tree.
func (r *Repo) ExportPaths(ctx context.Context, id string, paths []string) ([]string, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	set, err := r.exportFiles(ctx, id)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(paths, func(p string) bool { _, ok := set[p]; return !ok }), nil
}
