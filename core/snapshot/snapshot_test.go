package snapshot_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/snapshot"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func put(t *testing.T, dir, name, data string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0644); err != nil {
		t.Fatal(err)
	}
}

func want(t *testing.T, dir, name, data string) {
	t.Helper()
	got, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil || string(got) != data {
		t.Fatalf("%s = %q, %v; want %q", name, got, err, data)
	}
}

func absent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("%s should be absent, stat error = %v", path, err)
	}
}

func open(t *testing.T, work, store string, excludes ...string) *snapshot.Repo {
	t.Helper()
	r, err := snapshot.Open(t.Context(), work, store, "refs/test/snapshots", excludes)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func take(t *testing.T, r *snapshot.Repo) string {
	t.Helper()
	id, err := r.Snapshot(t.Context())
	if id == "" || err != nil {
		t.Fatalf("snapshot %q: %v", id, err)
	}
	return id
}

func TestConcurrentSnapshots(t *testing.T) {
	work, store := testdir.New(t), testdir.New(t)
	r := open(t, work, store)
	ids := []string{take(t, r)}
	// Two batches guarantee distinct trees even when an entire batch's writes
	// finish before its first snapshot scans the worktree.
	const workers = 5
	for batch := range 2 {
		var wg sync.WaitGroup
		start := make(chan struct{})
		group := make([]string, workers)
		for i := range workers {
			wg.Go(func() {
				<-start
				name := fmt.Sprintf("file-%d-%d", batch, i)
				if err := os.WriteFile(filepath.Join(work, name), []byte(name), 0600); err != nil {
					t.Error(err)
					return
				}
				id, err := r.Snapshot(t.Context())
				if err != nil {
					t.Error(err)
				}
				group[i] = id
			})
		}
		close(start)
		wg.Wait()
		ids = append(ids, group...)
	}
	tip := checkSnapshotHistory(t, store, ids)
	dir := testdir.New(t)
	if err := r.Materialize(t.Context(), tip, dir, false); err != nil {
		t.Fatal(err)
	}
	for batch := range 2 {
		for i := range workers {
			name := fmt.Sprintf("file-%d-%d", batch, i)
			want(t, dir, name, name)
		}
	}
}

func checkSnapshotHistory(t *testing.T, store string, ids []string) string {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "git", "--git-dir="+store, "rev-list", "--parents", "refs/test/snapshots").Output()
	if err != nil {
		t.Fatal(err)
	}
	chain := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(chain) < 3 {
		t.Fatalf("missing snapshots: %s", out)
	}
	found := map[string]bool{}
	parent := ""
	for i := len(chain) - 1; i >= 0; i-- {
		id, next, _ := strings.Cut(strings.TrimSpace(chain[i]), " ")
		if next != parent {
			t.Fatalf("nonlinear history: %s", out)
		}
		found[id] = true
		parent = id
	}
	for _, id := range ids {
		if !found[id] {
			t.Fatalf("snapshot %q missing from history %s", id, out)
		}
	}
	return parent
}

func restore(t *testing.T, r *snapshot.Repo, id string) {
	t.Helper()
	if err := r.Restore(t.Context(), id); err != nil {
		t.Fatal(err)
	}
}

func TestSnapshotDiffRestore(t *testing.T) {
	work, store := testdir.New(t), testdir.New(t)
	excludes := []string{"node_modules", "build/target"}
	r := open(t, work, store, excludes...)
	empty := take(t, r)
	files := map[string]string{
		".gitignore": "*.bin\n", "nested/lib/ignored.bin": "\x00\xff",
		"edited": "before\n", "removed": "only in first", "old name": "renamed content",
		"other/target": "included", "deep/node_modules/file": "included",
	}
	for name, data := range files {
		put(t, work, name, data)
	}
	protected := []string{".git/index", "nested/lib/.git", "node_modules/cache", "build/target/temp"}
	for _, name := range protected {
		put(t, work, name, "private")
	}
	first := take(t, r)
	checkInitialDiff(t, r, empty, first, files)
	for _, name := range protected {
		put(t, work, name, "private v2")
	}
	r = open(t, work, store, excludes...)
	if got := take(t, r); got != first {
		t.Fatalf("reopen / protected edits changed ID: %s != %s", got, first)
	}
	put(t, work, "edited", "after!\n")
	put(t, work, "added", "new file")
	if err := os.Remove(filepath.Join(work, "removed")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(work, "old name"), filepath.Join(work, "새 이름")); err != nil {
		t.Fatal(err)
	}
	second := take(t, r)
	checkEditedDiff(t, r, first, second)
	put(t, work, "extra/deeper/junk", "unrecorded")
	put(t, work, "nested/lib/ignored.bin", "changed")
	restore(t, r, first)
	for name, data := range files {
		want(t, work, name, data)
	}
	for _, name := range protected {
		want(t, work, name, "private v2")
	}
	for _, name := range []string{"added", "새 이름", "extra"} {
		absent(t, filepath.Join(work, name))
	}
	restore(t, r, second)
	if got := take(t, r); got != second {
		t.Fatalf("restored latest snapshot changed ID: %s", got)
	}
}

func checkInitialDiff(t *testing.T, r *snapshot.Repo, empty, first string, files map[string]string) {
	t.Helper()
	added, err := r.Diff(t.Context(), empty, first, 0)
	if err != nil || len(added.Changes) != len(files) || len(added.Patch) != 0 || !added.Truncated {
		t.Fatalf("initial diff: %+v, %v", added, err)
	}
	for _, c := range added.Changes {
		if _, ok := files[c.Path]; !ok || c.Status != "A" {
			t.Fatalf("unexpected initial change: %+v", c)
		}
	}
}

func checkEditedDiff(t *testing.T, r *snapshot.Repo, first, second string) {
	t.Helper()
	diff, err := r.Diff(t.Context(), first, second, 1<<20)
	if err != nil || diff.Truncated || !bytes.Contains(diff.Patch, []byte("-before\n+after!\n")) {
		t.Fatalf("full patch %q: %v", diff.Patch, err)
	}
	changes := map[string]snapshot.Change{}
	for _, c := range diff.Changes {
		changes[c.Path] = c
	}
	if !reflect.DeepEqual(changes, map[string]snapshot.Change{
		"edited": {Status: "M", Path: "edited"}, "removed": {Status: "D", Path: "removed"},
		"added": {Status: "A", Path: "added"}, "새 이름": {Status: "R", Path: "새 이름", OldPath: "old name"},
	}) {
		t.Fatal(diff.Changes)
	}
	for _, limit := range []int{0, 13, len(diff.Patch)} {
		short, err := r.Diff(t.Context(), first, second, limit)
		if err != nil || !reflect.DeepEqual(short.Changes, diff.Changes) || !bytes.Equal(short.Patch, diff.Patch[:limit]) || short.Truncated != (limit < len(diff.Patch)) {
			t.Fatalf("diff at %d: %+v, %v", limit, short, err)
		}
	}
}

func TestConfigurationAndRawBytes(t *testing.T) {
	work, store, home := testdir.New(t), testdir.New(t), testdir.New(t)
	marker := filepath.Join(home, "command-ran")
	shellMarker := "'" + strings.ReplaceAll(filepath.ToSlash(marker), "'", "'\\''") + "'"
	filter := "echo filter >> " + shellMarker + "; cat"
	hook := "#!/bin/sh\necho hook >> " + shellMarker + "\n"
	global := fmt.Sprintf("[filter \"x\"]\n clean = %q\n smudge = %q\n required = true\n", filter, filter)
	for _, name := range []string{".gitconfig", "xdg/git/config", "global", "system"} {
		put(t, home, name, global)
	}
	for k, v := range map[string]string{
		"HOME": home, "USERPROFILE": home, "XDG_CONFIG_HOME": filepath.Join(home, "xdg"),
		"GIT_CONFIG_GLOBAL": filepath.Join(home, "global"), "GIT_CONFIG_SYSTEM": filepath.Join(home, "system"),
		"GIT_DIR": filepath.Join(work, ".git"), "GIT_WORK_TREE": work,
		"GIT_CONFIG_COUNT": "1", "GIT_CONFIG_KEY_0": "filter.x.clean", "GIT_CONFIG_VALUE_0": filter,
		"GIT_TRACE": filepath.Join(home, "inherited-trace"),
	} {
		t.Setenv(k, v)
	}
	put(t, work, ".git/HEAD", "ref: refs/heads/main\n")
	for _, dir := range []string{".git/refs/heads", ".git/objects"} {
		if err := os.MkdirAll(filepath.Join(work, dir), 0755); err != nil {
			t.Fatal(err)
		}
	}
	put(t, work, ".git/config", global+"[core]\n fsmonitor = .git/hooks/monitor\n")
	for _, name := range []string{"monitor", "post-checkout", "post-index-change", "reference-transaction"} {
		name = ".git/hooks/" + name
		put(t, work, name, hook)
		if err := os.Chmod(filepath.Join(work, name), 0755); err != nil {
			t.Fatal(err)
		}
	}
	put(t, work, ".gitattributes", "* filter=x\n*.lf text eol=crlf -diff\n*.crlf text eol=lf\n*.raw working-tree-encoding=UTF-16LE\n")
	files := map[string]string{"data.lf": "one\ntwo\n", "data.crlf": "a\r\nb\r\n", "data.raw": "\xff\xfe\x00\xfd\x80"}
	for name, data := range files {
		put(t, work, name, data)
	}
	r := open(t, work, store)
	id := take(t, r)
	for name, data := range files {
		want(t, work, name, data)
		put(t, work, name, "replace me")
	}
	diff, err := r.Diff(t.Context(), id, take(t, r), 1<<20)
	if err != nil || !bytes.Contains(diff.Patch, []byte("-one\n-two\n")) {
		t.Fatalf("expected raw LF patch: %q, %v", diff.Patch, err)
	}
	restore(t, r, id)
	for name, data := range files {
		want(t, work, name, data)
	}
	absent(t, marker)
	absent(t, filepath.Join(home, "inherited-trace"))
	want(t, work, ".git/HEAD", "ref: refs/heads/main\n")
}

func TestRestoreConflictsAndFileTypes(t *testing.T) {
	work := testdir.New(t)
	r := open(t, work, testdir.New(t))
	put(t, work, "leaf", "file")
	put(t, work, "other/child", "child")
	first := take(t, r)
	if err := os.Remove(filepath.Join(work, "leaf")); err != nil {
		t.Fatal(err)
	}
	put(t, work, "leaf/.git", "keep")
	put(t, work, "extra", "witness")
	if err := r.Restore(t.Context(), first); err == nil {
		t.Fatal("expected protected conflict")
	}
	want(t, work, "leaf/.git", "keep")
	want(t, work, "extra", "witness")
	if err := os.Remove(filepath.Join(work, "leaf/.git")); err != nil {
		t.Fatal(err)
	}
	put(t, work, "leaf/child", "new")
	for _, name := range []string{"other/child", "other"} {
		if err := os.Remove(filepath.Join(work, name)); err != nil {
			t.Fatal(err)
		}
	}
	put(t, work, "other", "opposite")
	second := take(t, r)
	restore(t, r, first)
	want(t, work, "leaf", "file")
	want(t, work, "other/child", "child")
	restore(t, r, second)
	want(t, work, "leaf/child", "new")
	want(t, work, "other", "opposite")
}

func TestLinksAndPermissions(t *testing.T) {
	work := testdir.New(t)
	r := open(t, work, testdir.New(t))
	put(t, work, ".git/private", "private")
	put(t, work, "file", "original")
	id := take(t, r)
	file := filepath.Join(work, "file")
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(work, ".git/private"), file); err != nil {
		t.Fatal(err)
	}
	restore(t, r, id)
	want(t, work, ".git/private", "private")
	want(t, work, "file", "original")
	t.Run("symlink", func(t *testing.T) {
		link := filepath.Join(work, "link")
		if err := os.Symlink("file", link); err != nil {
			if runtime.GOOS == "windows" && errors.Is(err, syscall.Errno(1314)) { // ERROR_PRIVILEGE_NOT_HELD
				t.Skip(err)
			}
			t.Fatal(err)
		}
		if err := os.Chmod(file, 0755); err != nil {
			t.Fatal(err)
		}
		linked := take(t, r)
		restore(t, r, id)
		absent(t, link)
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(".git", "private"), file); err != nil {
			t.Fatal(err)
		}
		restore(t, r, linked)
		want(t, work, ".git/private", "private")
		want(t, work, "file", "original")
		got, err := os.Readlink(link)
		if err != nil || got != "file" {
			t.Fatalf("link = %q, %v", got, err)
		}
		if runtime.GOOS != "windows" {
			info, err := os.Stat(file)
			if err != nil || info.Mode().Perm()&0100 == 0 {
				t.Fatal("lost executable bit", err)
			}
		}
	})
}

func TestSameSizeAndTimestamp(t *testing.T) {
	work := testdir.New(t)
	r := open(t, work, testdir.New(t))
	var previous string
	for _, data := range []string{"aaa", "bbb"} {
		put(t, work, "file", data)
		ts := time.Unix(1000, 0)
		if err := os.Chtimes(filepath.Join(work, "file"), ts, ts); err != nil {
			t.Fatal(err)
		}
		id := take(t, r)
		if id == previous {
			t.Fatal("missed same-size edit with preserved timestamp")
		}
		previous = id
	}
}

func TestFileHashesUseSnapshotContents(t *testing.T) {
	work := testdir.New(t)
	r := open(t, work, testdir.New(t))
	put(t, work, "acceptance", "hello\n")
	put(t, work, "unrelated", "other")
	id := take(t, r)
	put(t, work, "acceptance", "changed")
	put(t, work, "later", "new")
	got, err := r.FileHashes(t.Context(), id, []string{"acceptance", "later"})
	want := map[string]string{"acceptance": "ce013625030ba8dba906f756967f9e9ca394464a"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("snapshot hashes = %v, %v, want %v", got, err, want)
	}
}

func TestRejectOverlappingStore(t *testing.T) {
	work := testdir.New(t)
	nested := filepath.Join(work, "new", "store")
	if _, err := snapshot.Open(t.Context(), work, nested, "refs/test/snapshots", nil); err == nil {
		t.Fatal("accepted in-tree store")
	}
	absent(t, filepath.Join(work, "new"))
}
