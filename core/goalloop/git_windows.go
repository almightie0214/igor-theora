package goalloop

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/snapshot"
)

type localGit struct {
	exe, empty string
	env        []string
}

func isolatedGit(dir string) (localGit, error) {
	exe, err := gitops.Executable()
	g := localGit{exe: exe, empty: filepath.Join(dir, "empty-config")}
	if err != nil {
		return g, err
	}
	if err := os.WriteFile(g.empty, nil, 0600); err != nil {
		return g, err
	}
	for _, key := range []string{"PATH", "SystemRoot", "WINDIR"} {
		if v, ok := os.LookupEnv(key); ok {
			g.env = append(g.env, key+"="+v)
		}
	}
	g.env = append(g.env, "HOME="+dir, "USERPROFILE="+dir, "XDG_CONFIG_HOME="+dir,
		"GIT_CONFIG_GLOBAL="+g.empty, "GIT_CONFIG_NOSYSTEM=1", "GIT_ATTR_NOSYSTEM=1",
		"GIT_ALLOW_PROTOCOL=file", "GIT_TERMINAL_PROMPT=0", "LC_ALL=C",
		"GIT_AUTHOR_NAME=Theora", "GIT_COMMITTER_NAME=Theora",
		"GIT_AUTHOR_EMAIL=theora@localhost", "GIT_COMMITTER_EMAIL=theora@localhost")
	return g, nil
}

func (g localGit) run(ctx context.Context, dir string, stdin []byte, args ...string) ([]byte, error) {
	flags := []string{"-c", "core.hooksPath=" + g.empty, "-c", "core.attributesFile=" + g.empty,
		"-c", "core.excludesFile=" + g.empty, "-c", "core.fsmonitor=false", "-c", "core.autocrlf=false",
		"-c", "gc.auto=0", "-c", "maintenance.auto=false", "--no-optional-locks", "--no-replace-objects"}
	cmd := exec.CommandContext(ctx, g.exe, append(flags, args...)...)
	cmd.Dir, cmd.Env, cmd.Stdin = dir, g.env, bytes.NewReader(stdin)
	out, err := cmd.Output()
	if e, ok := errors.AsType[*exec.ExitError](err); ok {
		return nil, fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(string(e.Stderr)))
	}
	return out, err
}

func (g localGit) fetch(ctx context.Context, dir, source, oid string) error {
	_, err := g.run(ctx, dir, nil, "fetch", "--no-write-fetch-head", "--no-tags", "--no-recurse-submodules", "--", source, oid)
	return err
}

// Fetching the pinned local commit avoids shared objects, inherited remotes
// and any dependence on the target checkout or its uncommitted changes.
func (g localGit) copyBase(ctx context.Context, dir, source, oid string) error {
	format := "sha1"
	if len(oid) == 64 {
		format = "sha256"
	}
	if _, err := g.run(ctx, filepath.Dir(dir), nil, "init", "--template=", "--object-format="+format, "--", dir); err != nil {
		return err
	}
	return g.fetch(ctx, dir, source, oid)
}

func (r *run) prepare(ctx context.Context) error {
	g, err := isolatedGit(r.dir)
	if err != nil {
		return err
	}
	out, err := g.run(ctx, r.goal.Repo, nil, "rev-parse", "--verify", "--end-of-options", r.goal.Base+"^{commit}")
	if err != nil {
		return err
	}
	r.parent = strings.TrimSpace(string(out))
	emptyTree, err := g.run(ctx, r.goal.Repo, nil, "hash-object", "-t", "tree", "--stdin")
	if err != nil {
		return err
	}
	g.env = append(g.env, "GIT_ATTR_SOURCE="+strings.TrimSpace(string(emptyTree)))
	r.git = g
	// Pin base in a harness-owned repository for the life of the run, even
	// if the source branch moves or the implementer replaces its own .git.
	export := r.exportDir()
	if err := g.copyBase(ctx, export, r.goal.Repo, r.parent); err != nil {
		return err
	}
	if _, err := g.run(ctx, export, nil, "update-ref", "--no-deref", "HEAD", r.parent); err != nil {
		return err
	}
	if err := g.copyBase(ctx, r.work, export, r.parent); err != nil {
		return err
	}
	if _, err := g.run(ctx, r.work, nil, "checkout", "--detach", r.parent, "--"); err != nil {
		return err
	}
	root, err := os.OpenRoot(r.work)
	if err != nil {
		return err
	}
	defer root.Close()
	r.store, err = snapshot.Open(ctx, r.work, r.storeDir(), r.ref, r.goal.Exclude)
	if err != nil {
		return err
	}
	if err := r.prepareLocalFiles(ctx, root); err != nil {
		return err
	}
	for name, dest := range map[string]*string{"AGENTS.md": &r.agents, "CLAUDE.md": &r.claude} {
		data, err := root.ReadFile(name)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		*dest = string(data)
	}
	r.base, err = r.store.Snapshot(ctx)
	r.current = r.base
	return err
}

func (r *run) storeDir() string  { return filepath.Join(r.project, "internal.git") }
func (r *run) exportDir() string { return filepath.Join(r.dir, "export") }

func (r *run) export(ctx context.Context) (string, error) {
	dir := r.exportDir()
	g := r.git
	repo, err := snapshot.Open(ctx, dir, r.storeDir(), r.ref, slices.Concat(r.goal.Exclude, r.localFiles))
	if err != nil {
		return "", err
	}
	if err := repo.Restore(ctx, r.current); err != nil {
		return "", err
	}
	// Seed the clean index with base modes (Windows has no executable bit).
	if _, err := g.run(ctx, dir, nil, "read-tree", r.parent); err != nil {
		return "", err
	}
	if _, err := g.run(ctx, dir, nil, "add", "-A", "--", "."); err != nil {
		return "", err
	}
	ignored, err := g.run(ctx, dir, nil, "ls-files", "-zci", "--exclude-standard")
	if err != nil {
		return "", err
	}
	if len(ignored) != 0 {
		if _, err := g.run(ctx, dir, ignored, "update-index", "--force-remove", "-z", "--stdin"); err != nil {
			return "", err
		}
	}
	if _, err := g.run(ctx, dir, nil, "commit", "--allow-empty", "-m", "Theora: "+r.goal.ID); err != nil {
		return "", err
	}
	out, err := g.run(ctx, dir, nil, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	oid := strings.TrimSpace(string(out))
	if err := g.fetch(ctx, r.goal.Repo, dir, oid); err != nil {
		return "", err
	}
	// Create only. A concurrent or earlier run owns any existing branch.
	_, err = g.run(ctx, r.goal.Repo, nil, "update-ref", "refs/heads/theora/"+r.goal.ID, oid, strings.Repeat("0", len(oid)))
	return oid, err
}
