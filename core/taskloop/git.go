package taskloop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/gate"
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
		"-c", "gc.auto=0", "-c", "maintenance.auto=false", "-c", gitops.LongPaths,
		"--no-optional-locks", "--no-replace-objects"}
	cmd := exec.CommandContext(ctx, g.exe, append(flags, args...)...)
	cmd.Dir, cmd.Env, cmd.Stdin = dir, g.env, bytes.NewReader(stdin)
	out, err := cmd.Output()
	if e, ok := errors.AsType[*exec.ExitError](err); ok {
		return out, gitops.CommandError(args, err, e.Stderr)
	}
	return out, err
}

func (g localGit) fetch(ctx context.Context, dir, source, oid string) error {
	_, err := g.run(ctx, dir, nil, "fetch", "--quiet", "--no-write-fetch-head", "--no-tags", "--no-recurse-submodules", "--", source, oid)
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
	var pinned checkout
	if r.previous != nil && len(r.previous.Checkout) > 0 {
		if err := json.Unmarshal(r.previous.Checkout, &pinned); err != nil {
			return err
		}
	}
	// Ask before any model work: the landing commit carries this identity.
	if r.ident, err = userIdentity(ctx, r.task.Repo); err != nil {
		return fmt.Errorf("착륙 커밋에 쓸 Git 사용자 이름·메일 확인 실패: %w\n설정(이 저장소만): git -C \"%s\" config user.name \"이름\" / git -C \"%s\" config user.email \"메일\"\n설정(모든 저장소): git config --global user.name \"이름\" / git config --global user.email \"메일\"", err, r.task.Repo, r.task.Repo)
	}
	r.heads = pinned.Heads
	r.conflicts = pinned.Conflicts
	r.parent = pinned.Parent
	if r.parent == "" {
		if err := r.pinBase(ctx, g); err != nil {
			return err
		}
	}
	g.env = append(g.env, "GIT_ATTR_SOURCE="+emptyTree(r.parent))
	r.git = g
	if err := r.checkoutBase(ctx); err != nil {
		return err
	}
	root, err := os.OpenRoot(r.work)
	if err != nil {
		return err
	}
	defer root.Close()
	r.store, err = snapshot.Open(ctx, r.work, r.storeDir(), r.ref, r.task.Exclude)
	if err != nil {
		return err
	}
	if err = r.prepareTree(ctx, root, pinned); err != nil {
		return err
	}
	return r.restoreGate(ctx, pinned)
}

func (r *run) restoreGate(ctx context.Context, pinned checkout) error {
	r.gateConflict, r.resolvedGate = pinned.GateConflict, pinned.ResolvedGate
	if pinned.Pending != "" {
		if err := r.applyCatchUp(ctx, pinned.Pending); err != nil {
			return err
		}
	}
	if len(r.conflicts) > 0 {
		r.notice += "\nbase 병합 충돌: " + strings.Join(r.conflicts, ", ")
	}
	if r.gateConflict {
		return nil
	}
	if r.resolvedGate != nil {
		r.definition = *r.resolvedGate
		return nil
	}
	digest, err := r.loadDefinition(ctx, r.parent, false)
	if err != nil || pinned.Base != "" {
		return err
	}
	if err = r.verifyDefinition(ctx, digest); err != nil {
		return err
	}
	return r.opts.Store.SaveCheckout(r.task.ID, r.checkoutRecord())
}

func (r *run) storeDir() string  { return filepath.Join(r.project, "internal.git") }
func (r *run) exportDir() string { return filepath.Join(r.dir, "export") }

type checkout struct {
	Pending      string
	Conflicts    []string
	GateConflict bool
	ResolvedGate *gate.Definition
	Parent, Base string
	Local        []string
	Heads        baseHeads
}

// pinBase fixes the local base commit of a new run and copies it into the
// export. The user's Git reads it: a repository that Git does not trust stops
// here with Git's own message, and only a trusted one becomes the copy's source.
func (r *run) pinBase(ctx context.Context, g localGit) error {
	var err error
	r.parent, err = userValue(ctx, r.task.Repo, "rev-parse", "--verify", "--end-of-options", "refs/heads/"+r.task.Base)
	if err != nil {
		return err
	}
	r.heads.Local = r.parent
	if err = refuseLFS(ctx, r.task.Repo, r.parent); err != nil {
		return err
	}
	return g.copyBase(ctx, r.exportDir(), r.task.Repo, r.parent)
}

func (r *run) checkoutBase(ctx context.Context) error {
	if _, err := r.git.run(ctx, r.exportDir(), nil, "checkout", "--force", "--detach", r.parent, "--"); err != nil {
		return err
	}
	if err := r.git.copyBase(ctx, r.work, r.exportDir(), r.parent); err != nil {
		return err
	}
	_, err := r.git.run(ctx, r.work, nil, "checkout", "--detach", r.parent, "--")
	return err
}

// emptyTree names the empty tree in the object format of oid. As the
// attribute source it keeps attribute files in a checkout from changing bytes.
func emptyTree(oid string) string {
	if len(oid) == 64 {
		return "6ef19b41225c5369f1c104d45d8d85efa9b057b53b14b4b9b939dd74decc5321"
	}
	return "4b825dc642cb6eb9a060e54bf8d69288fbee4904"
}

func (r *run) prepareTree(ctx context.Context, root *os.Root, pinned checkout) error {
	if pinned.Base != "" {
		r.base, r.localFiles = pinned.Base, pinned.Local
		if _, err := r.checkoutPaths(root); err != nil {
			return err
		}
	} else if err := r.prepareLocalFiles(ctx, root); err != nil {
		return err
	}
	// Pin the base first: no snapshot or restore records or removes what its
	// ignore rules skip, such as a dependency folder left by an earlier run.
	r.store.SetExportBase(r.exportDir(), r.localFiles)
	if pinned.Base != "" {
		if err := r.store.Restore(ctx, r.base); err != nil {
			return err
		}
	} else {
		base, err := r.store.Snapshot(ctx)
		if err != nil {
			return err
		}
		r.base = base
	}
	for name, dest := range map[string]*string{"AGENTS.md": &r.agents, "CLAUDE.md": &r.claude} {
		data, err := root.ReadFile(name)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		*dest = string(data)
	}
	r.current = r.base
	if pinned.Base == "" {
		return nil
	}
	tip, err := r.store.Tip(ctx)
	if err != nil {
		return err
	}
	r.current = tip
	return r.store.Restore(ctx, tip)
}

func (r *run) checkoutRecord() checkout {
	return checkout{Conflicts: r.conflicts, GateConflict: r.gateConflict, ResolvedGate: r.resolvedGate, Parent: r.parent, Base: r.base, Local: r.localFiles, Heads: r.heads}
}
