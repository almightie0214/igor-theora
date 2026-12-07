package taskloop_test

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/snapshot"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestTaskLocalFiles(t *testing.T) {
	t.Parallel()
	g, o, p := fixture(t, testdir.New(t))
	git(t, g.Repo, "switch", "-c", "working")
	prepareLocalFixture(t, g.Repo)
	if runtime.GOOS == "linux" {
		if err := os.Chmod(filepath.Join(g.Repo, "live.only"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	git(t, g.Repo, "branch", "-f", g.Base, "HEAD")
	before := checkoutContents(t, g.Repo)
	status := git(t, g.Repo, "status", "--porcelain", "-uall")
	start := o.StartWorker
	o.StartWorker = func(ctx context.Context, exe, dir string, policy sandbox.Policy, env sandbox.Env) (taskloop.Worker, error) {
		if filepath.Base(dir) == "work" {
			for name, want := range map[string]string{
				".env": "local\r\n", "config/local.json": "{\"local\":true}", "live.only": "live",
				"base": "base", "pinned": "base content", "vendor/tracked": "tracked",
				"replaced/.env": "nested",
			} {
				if got := get(t, dir, name); got != want {
					t.Errorf("%s = %q, want %q", name, got, want)
				}
			}
			if runtime.GOOS == "linux" {
				info, err := os.Stat(filepath.Join(dir, "live.only"))
				if err != nil {
					t.Fatal(err)
				}
				if info.Mode().Perm()&0100 == 0 {
					t.Fatal("ignored helper lost its executable bit")
				}
			}
			checkAbsent(t, dir, "node_modules", "large", "draft.txt", "base.only", "vendor/.env", "linked", "inner/.git", "env-link")
		} else if got := get(t, dir, ".env"); got != "local\r\n" {
			t.Fatalf("reviewed .env = %q", got)
		}
		return start(ctx, exe, dir, policy, env)
	}
	p.turns = []codex.Response{
		reply(tool("shell", map[string]string{"command": shellLine("del .env", "rm .env")}), write(".env", "model change"),
			write(".gitignore", ""), write("result", "published"), report("done", "ready")),
		reply(report("done", "accepted")),
	}
	res, err := run(t.Context(), g.ID, o)
	if err != nil || res.Reason != "passed" {
		t.Fatalf("Run = %+v, %v", res, err)
	}
	files := strings.Split(git(t, g.Repo, "ls-tree", "-r", "--name-only", res.Commit), "\n")
	for _, name := range []string{".env", "config/local.json", "live.only"} {
		if slices.Contains(files, name) {
			t.Errorf("published local file %q", name)
		}
	}
	if got := git(t, g.Repo, "show", res.Commit+":result"); got != "published" {
		t.Fatalf("published result = %q", got)
	}
	checkLocalRestore(t, g.ID, res.Dir)
	if after := checkoutContents(t, g.Repo); !maps.Equal(before, after) {
		t.Errorf("source checkout changed: before %q, after %q", before, after)
	}
	if after := git(t, g.Repo, "status", "--porcelain", "-uall"); after != status {
		t.Errorf("source status changed: before %q, after %q", status, after)
	}
}

func prepareLocalFixture(t *testing.T, repo string) {
	t.Helper()
	baseRules := ".env\nconfig/local.json\nnode_modules/\nvendor/\nbase.only\n"
	put(t, filepath.Join(repo, ".gitignore"), baseRules)
	for name, data := range map[string]string{"large/tracked": "excluded", "vendor/tracked": "tracked", "pinned": "base content"} {
		if err := os.MkdirAll(filepath.Join(repo, filepath.Dir(name)), 0700); err != nil {
			t.Fatal(err)
		}
		put(t, filepath.Join(repo, name), data)
	}
	git(t, repo, "add", "-f", ".gitignore", "large", "pinned", "vendor/tracked")
	git(t, repo, "commit", "-m", "tracked fixture")
	git(t, repo, "rm", "--cached", "pinned")
	put(t, filepath.Join(repo, "replaced"), "staged file")
	git(t, repo, "add", "replaced")
	if err := os.Remove(filepath.Join(repo, "replaced")); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(repo, ".gitignore"), strings.ReplaceAll(baseRules, "base.only", "live.only\npinned\nenv-link"))
	for name, data := range map[string]string{
		".env": "local\r\n", "config/local.json": "{\"local\":true}", "node_modules/pkg/index.js": "package",
		"draft.txt": "draft", "base": "dirty", "pinned": "local collision", "large/.env": "excluded",
		"live.only": "live", "base.only": "unignored", "vendor/.env": "ignored directory",
		"inner/.git/.env": "private", "replaced/.env": "nested",
	} {
		if err := os.MkdirAll(filepath.Join(repo, filepath.Dir(name)), 0700); err != nil {
			t.Fatal(err)
		}
		put(t, filepath.Join(repo, name), data)
	}
	outside := testdir.New(t)
	put(t, filepath.Join(outside, ".env"), "outside")
	linkDirectory(t, repo, outside)
	if err := os.Symlink(filepath.Join(outside, ".env"), filepath.Join(repo, "env-link")); err != nil {
		t.Logf("file symlink fixture unavailable: %v", err)
	}
}

func checkoutContents(t *testing.T, repo string) map[string]string {
	t.Helper()
	files := make(map[string]string)
	err := fs.WalkDir(os.DirFS(repo), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name == ".git" {
			return fs.SkipDir
		}
		switch {
		case d.IsDir():
			files[name] = "dir"
		case d.Type().IsRegular():
			files[name] = "file " + get(t, repo, name)
		default:
			target, err := os.Readlink(filepath.Join(repo, name))
			if err != nil {
				return err
			}
			files[name] = "link " + target
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func checkAbsent(t *testing.T, dir string, names ...string) {
	t.Helper()
	for _, name := range names {
		if _, err := os.Lstat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected %s absent in %s, got %v", name, dir, err)
		}
	}
}

func checkLocalRestore(t *testing.T, id, runDir string) {
	t.Helper()
	storeDir := filepath.Join(filepath.Dir(filepath.Dir(runDir)), "internal.git")
	work := testdir.New(t)
	store, err := snapshot.Open(t.Context(), work, storeDir, snapshotRef(id, runDir), nil)
	if err != nil {
		t.Fatal(err)
	}
	ids := strings.Fields(git(t, storeDir, "rev-list", "--reverse", snapshotRef(id, runDir)))
	if len(ids) < 2 {
		t.Fatal("missing tool snapshots", ids)
	}
	if err := store.Restore(t.Context(), ids[1]); err != nil {
		t.Fatal(err)
	}
	checkAbsent(t, work, ".env")
	if err := store.Restore(t.Context(), ids[0]); err != nil {
		t.Fatal(err)
	}
	if got := get(t, work, ".env"); got != "local\r\n" {
		t.Fatalf("restored .env = %q", got)
	}
}
