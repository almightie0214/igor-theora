package main_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"

	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func policyDB(t *testing.T, home string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(home, "data", "theora.sqlite3")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	return db
}

func policyAge(t *testing.T, db *sql.DB, column, id string, days int) {
	t.Helper()
	res, err := db.Exec("UPDATE item_lifetimes SET "+column+"=? WHERE id=?", time.Now().UTC().Add(-24*time.Hour*time.Duration(days)).Format(time.RFC3339Nano), id)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		t.Fatalf("age %s: %d, %v", id, n, err)
	}
}

func checkArchivePacks(t *testing.T, home string, ids ...string) {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(home, "archive", "*", "*.tar.gz"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, path := range paths {
		names = append(names, filepath.Base(path))
	}
	var want []string
	for _, id := range ids {
		want = append(want, id+".tar.gz")
	}
	slices.Sort(want)
	slices.Sort(names)
	if !slices.Equal(names, want) {
		t.Fatalf("archive packs: %v, want %v", names, want)
	}
}

// waitPack waits until all of an archived item is in its pack, and nothing of it elsewhere.
func (c *testConsole) waitPack(id string) (pack string) {
	c.t.Helper()
	c.waitResult("pack of "+id, func() bool {
		var left []string
		for _, pattern := range []string{"archive/*/" + id + ".*", "archive/*/." + id + ".tmp", "projects/*/conversations/" + id, "projects/*/runs/" + id + "-*"} {
			paths, err := filepath.Glob(filepath.Join(c.home, filepath.FromSlash(pattern)))
			if err != nil {
				c.t.Fatal(err)
			}
			left = append(left, paths...)
		}
		if len(left) != 1 || filepath.Base(left[0]) != id+".tar.gz" {
			return false
		}
		pack = left[0]
		return true
	})
	return pack
}

func policyRows(t *testing.T, db *sql.DB, query string, args ...any) int {
	t.Helper()
	var count int
	if err := db.QueryRow(query, args...).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

// A console restart archives both kinds of inactive items, preserving a running Task and recently opened items.
func TestSRTConsoleArchivesInactiveItems(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	j := consoleNewJob(t)
	j.finish()
	second := consoleAddJob(t, j.home, j.profile, j.repo)
	second.work = []codex.Item{testdir.Call("write", "path", "second.txt", "content", "Second edition")}
	second.finish()
	active := consoleAddJob(t, j.home, j.profile, j.repo)
	recent := registerTask(t, j.home, j.profile, j.repo, "Recent task", "Recent task is retained")
	model := testdir.ModelServer(t, func(*http.Request, codex.Request) (codex.Response, error) { return testdir.Text("Edition ready."), nil })
	c := startConsole(t, j.home, j.profile, model)
	path, _ := archiveChat(t, c, j.repo)
	chat := filepath.Base(path)
	// Nobody has looked at what this one answers, so it stays however old it is.
	other := c.createConversation(j.repo, "Keep this conversation open")
	// What the person asked on the side of this one would go with it.
	asked, _ := archiveChat(t, c, j.repo)
	c.call("POST", asked+"/side", map[string]any{"text": "Aside", "model": modelTarget("openai", "chat")}, 200)
	asked = filepath.Base(asked)
	c.call("POST", "/api/seen", map[string]any{"ids": []string{chat, asked, j.id, second.id}}, 200)
	c.stop()
	holdPolicyTask(t, active)
	db := policyDB(t, j.home)
	for _, id := range []string{chat, asked, j.id, second.id, active.id, filepath.Base(other)} {
		policyAge(t, db, "opened_at", id, 8)
	}
	repo := oneArchivePath(t, j.home, "projects", "*", "internal.git")
	for _, id := range []string{j.id, second.id} {
		if taskRefs(t, repo, id) == "" {
			t.Fatalf("missing fixture refs for %s", id)
		}
	}
	trace := filepath.Join(testdir.New(t), "archive-trace.jsonl")
	if _, err := testdir.Git(repo, "config", "--file", filepath.Join(repo, "snapshot-empty-config"), "trace2.eventTarget", filepath.ToSlash(trace)); err != nil {
		t.Fatal(err)
	}
	// Reconciliation clears the interrupted archive before trying the Task
	// lock. Startup has a larger abandoned run to clear under that same lock.
	run := oneArchivePath(t, j.home, "projects", "*", "runs", j.id+"-*")
	stage := filepath.Join(j.home, "archive", filepath.Base(filepath.Dir(repo)), "."+j.id+".tmp")
	for dir, count := range map[string]int{stage: 512, run: 2048, filepath.Join(run, "index-copy-old", "a", "b"): 2048} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		for i := range count {
			if err := os.WriteFile(filepath.Join(dir, "index-copy-"+strconv.Itoa(i)), nil, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	c = restartDuringArchive(t, j, model, repo, other, recent, run, oneArchivePath(t, j.home, "projects", "*", "runs", second.id+"-*"))
	c.waitPack(second.id)
	c.waitPack(chat)
	c.waitResult("automatic archive and Git cleanup", func() bool {
		var items []struct{ ID string }
		c.get("/api/archives", &items)
		var archived []string
		for _, item := range items {
			archived = append(archived, item.ID)
		}
		if !slices.Contains(archived, second.id) || !slices.Contains(archived, chat) {
			return false
		}
		// The batch marker is removed only after Git finishes pruning.
		_, err := os.Stat(filepath.Join(repo, "theora-prune-pending"))
		if os.IsNotExist(err) && !slices.Contains(archived, j.id) {
			t.Fatalf("automatic archive missed completed Task %s, archived %v", j.id, archived)
		}
		return os.IsNotExist(err)
	})
	for _, id := range []string{j.id, second.id} {
		if refs := taskRefs(t, repo, id); refs != "" {
			t.Fatalf("%s still has refs after archive: %s", id, refs)
		}
	}
	checkArchiveGitCalls(t, trace, 2)
	checkArchivePacks(t, j.home, j.id, second.id, chat)
	checkPolicyList(t, c, "/api/tasks", map[string]bool{j.id: true, second.id: true, active.id: false, recent: false})
	checkPolicyList(t, c, "/api/conversations", map[string]bool{chat: true, asked: false, filepath.Base(other): false})
	for _, pattern := range []string{filepath.Join("runs", j.id+"-*"), filepath.Join("conversations", chat)} {
		files, err := filepath.Glob(filepath.Join(j.home, "projects", "*", pattern))
		if err != nil || len(files) != 0 {
			t.Fatalf("live files left: %v, %v", files, err)
		}
	}
	if n := policyRows(t, db, `SELECT (SELECT count(*) FROM conversations WHERE id=?1)+(SELECT count(*) FROM tasks WHERE id=?2)
	+(SELECT count(*) FROM human_words WHERE conversation_id=?1)+(SELECT count(*) FROM sessions WHERE task_id=?2)
	+(SELECT count(*) FROM events WHERE conversation_id=?1 OR task_id=?2)
	+(SELECT count(*) FROM usage WHERE conversation_id=?1 OR task_id=?2)`, chat, j.id); n != 0 {
		t.Fatalf("%d live records left", n)
	}
}

// checkUnreadableExpiry checks that a settings file with a part that means nothing deletes no archive, whatever the rest of
// it says, and puts nothing away that nobody opened for long, and that the first choices take the place of no file that can be read.
func checkUnreadableExpiry(t *testing.T, home, profile, idle string, ids []string) {
	t.Helper()
	settings := filepath.Join(home, "config", "console.json")
	saved, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	// The sweep drops this one last.
	last := filepath.Join(filepath.Dir(oneArchivePath(t, home, "archive", "*", ids[0]+".tar.gz")), "T-999.tar.gz.delete")
	for path, text := range map[string]string{settings: `{"delete_after":30,"theme":"dusk"}`, last: ""} {
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	c := startConsole(t, home, profile, "")
	defer c.stop()
	c.waitResult("sweep without settings", func() bool { _, err := os.Stat(last); return os.IsNotExist(err) })
	checkArchivePacks(t, home, ids...)
	checkPolicyList(t, c, "/api/tasks", map[string]bool{idle: false, ids[0]: true, ids[1]: true, ids[2]: true, ids[3]: true})
	c.call("PUT", "/api/settings/console", map[string]int{"delete_after": 30}, 409)
	checkArchivePacks(t, home, ids...)
	var problems struct{ Files []struct{ Name string } }
	if c.get("/api/problems", &problems); len(problems.Files) != 1 || problems.Files[0].Name != "console.json" {
		t.Fatalf("unreadable files: %+v", problems)
	}
	if err := os.WriteFile(settings, saved, 0600); err != nil {
		t.Fatal(err)
	}
	c.call("POST", "/api/settings/console/rewrite", map[string]any{}, 409)
	if now, err := os.ReadFile(settings); err != nil || !slices.Equal(now, saved) {
		t.Fatalf("settings after a refused rewrite: %s, %v", now, err)
	}
}

func taskRefs(t *testing.T, repo, id string) string {
	t.Helper()
	refs, err := testdir.Git(repo, "for-each-ref", "--format=%(refname)", "refs/theora/"+id+"/")
	if err != nil {
		t.Fatal(err)
	}
	return refs
}

// Hold the project's snapshot lock across startup and unrelated detail and message requests.
func restartDuringArchive(t *testing.T, j *consoleJob, model, repo, chat, task, firstRun, secondRun string) *testConsole {
	t.Helper()
	release, err := fileio.LockFile(t.Context(), filepath.Join(filepath.Dir(repo), "objects.lock"), false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := release(); err != nil {
			t.Error(err)
		}
	}()
	c := startConsole(t, j.home, j.profile, model)
	// Publication removes the run just before deleting refs under the exclusive
	// snapshot lock. Either Task can reach this point if the other was skipped.
	c.waitCleanup()
	runs, err := os.Open(filepath.Dir(firstRun))
	if err != nil {
		t.Fatal(err)
	}
	defer runs.Close()
	waitDirectory(t, runs.Name(), "either completed Task to reach Git cleanup", func() int {
		first := remainingRunEntries(t, runs, filepath.Base(firstRun))
		if first == 0 {
			return 0
		}
		second := remainingRunEntries(t, runs, filepath.Base(secondRun))
		if second == 0 {
			return 0
		}
		return first + second
	}, firstRun, secondRun)
	c.call("GET", "/api/tasks/"+task, nil, 200)
	c.call("GET", chat, nil, 200)
	c.sendMessage(chat, "Continue while archiving")
	return c
}

// Count the directory itself until it disappears. ReadLocalDir lets the
// console delete it while we count, even on Windows. Never follow links.
func remainingRunEntries(t *testing.T, runs *os.File, dir string) int {
	t.Helper()
	entries, err := fileio.ReadLocalDir(runs, dir)
	if err != nil {
		if _, statErr := os.Stat(filepath.Join(runs.Name(), dir)); os.IsNotExist(statErr) {
			return 0
		}
		t.Fatal(err)
	}
	left := 1
	for _, entry := range entries {
		if entry.IsDir() {
			left += remainingRunEntries(t, runs, filepath.Join(dir, entry.Name()))
		} else {
			left++
		}
	}
	return left
}

func checkArchiveGitCalls(t *testing.T, trace string, tasks int) {
	t.Helper()
	data, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	prunes, updates := 0, 0
	for line := range strings.Lines(string(data)) {
		var record struct {
			Event string
			Argv  []string
		}
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatal(err)
		}
		args := record.Argv
		if record.Event != "start" || len(args) < 2 {
			continue
		}
		switch {
		case slices.Equal(args[len(args)-2:], []string{"gc", "--prune=now"}):
			prunes++
		case slices.Equal(args[len(args)-2:], []string{"update-ref", "--stdin"}):
			updates++
		}
	}
	if prunes != 1 || updates != tasks {
		t.Fatalf("archiving %d Tasks: got %d update-ref --stdin and %d gc --prune=now", tasks, updates, prunes)
	}
	t.Logf("%d Tasks: %d update-ref --stdin, %d gc --prune=now", tasks, updates, prunes)
}

func holdPolicyTask(t *testing.T, j *consoleJob) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	entered, done := make(chan struct{}, 1), make(chan error, 1)
	j.onPlan = func(req context.Context) error {
		select {
		case entered <- struct{}{}:
		default:
		}
		<-req.Done()
		return req.Err()
	}
	opts := taskOptions(j.home, j.profile)
	server := testdir.TaskModel(t, j.answer())
	activity := make(testdir.OutputActivity, 1)
	opts.Progress = activity
	go func() { done <- testdir.RunTask(ctx, j.id, server, opts) }()
	t.Cleanup(func() {
		cancel()
		if done != nil {
			if err := <-done; !errors.Is(err, context.Canceled) {
				t.Errorf("stopped Task: %v", err)
			}
		}
	})
	wait, cancelWait := testdir.IdleContext(t.Context(), activity, 30*time.Second, nil)
	defer cancelWait()
	select {
	case <-entered:
	case err := <-done:
		done = nil
		t.Fatalf("Task stopped before planning: %v", err)
	case <-wait.Done():
		t.Fatalf("Task did not start planning: %v", context.Cause(wait))
	}
}

func checkPolicyList(t *testing.T, c *testConsole, url string, want map[string]bool) {
	t.Helper()
	var rows []struct {
		ID, Title, Repo, Project, Status string
		CreatedAt                        string `json:"created_at"`
		OpenedAt                         string `json:"opened_at"`
		Archived                         bool
	}
	c.get(url, &rows)
	if len(rows) != len(want) {
		t.Fatalf("%s: %v; want %v", url, rows, want)
	}
	for _, row := range rows {
		archived, ok := want[row.ID]
		if !ok || archived != row.Archived || row.Repo+row.Project == "" || row.Title == "" || row.Status == "" || row.CreatedAt == "" || row.OpenedAt == "" {
			t.Errorf("unexpected item in %s: %+v", url, row)
		}
	}
}

// Archive age starts at packing. The default keeps old packs through a restart.
func TestConsoleArchiveExpiry(t *testing.T) {
	t.Parallel()
	home, profile := configuredHome(t)
	repo := projectRepo(t)
	var ids []string
	for range 5 {
		ids = append(ids, registerTask(t, home, profile, repo, "Edition note", "The note is ready"))
	}
	c := startConsole(t, home, profile, "")
	c.waitCleanup()
	db := policyDB(t, home)
	for _, id := range ids {
		c.call("POST", "/api/tasks/"+id+"/archive", nil, 200)
	}
	for _, id := range ids {
		c.waitPack(id)
	}
	policyAge(t, db, "archived_at", ids[0], 31)
	policyAge(t, db, "archived_at", ids[1], 3)
	c.stop()
	c = startConsole(t, home, profile, "")
	type item struct {
		ID         string
		ArchivedAt string `json:"archived_at"`
	}
	var items []item
	c.get("/api/archives", &items)
	if len(items) != 5 {
		t.Fatalf("archives kept by default: %+v", items)
	}
	for _, item := range items {
		at, err := time.Parse(time.RFC3339Nano, item.ArchivedAt)
		if err != nil || (item.ID == ids[0]) != (time.Since(at) > 30*24*time.Hour) {
			t.Fatalf("archive %s: archived at %q", item.ID, item.ArchivedAt)
		}
	}
	checkArchivePacks(t, home, ids...)
	c.call("PUT", "/api/settings/console", map[string]int{"delete_after": 30}, 200)
	checkArchivePacks(t, home, ids[1:]...)
	checkPolicyList(t, c, "/api/tasks", map[string]bool{ids[1]: true, ids[2]: true, ids[3]: true, ids[4]: true})
	policyAge(t, db, "archived_at", ids[1], 31)
	c.stop()
	idle := registerTask(t, home, profile, repo, "Edition note", "The note is ready")
	policyAge(t, db, "opened_at", idle, 8)
	checkUnreadableExpiry(t, home, profile, idle, ids[1:])
	c = startConsole(t, home, profile, "")
	c.waitResult("expired archive removal", func() bool {
		c.get("/api/archives", &items)
		return len(items) == 4 && !slices.ContainsFunc(items, func(i item) bool { return i.ID == ids[1] })
	})
	// With settings that can be read again, the idle one is put away too.
	ids = append(ids, idle)
	c.waitPack(idle)
	checkArchivePacks(t, home, ids[2:]...)
	c.call("POST", "/api/archives/delete", map[string][]string{"ids": {ids[2]}}, 200)
	checkArchivePacks(t, home, ids[3:]...)
	checkPolicyList(t, c, "/api/tasks", map[string]bool{ids[3]: true, ids[4]: true, idle: true})
	c.call("POST", "/api/archives/delete", map[string][]string{"ids": ids[3:]}, 200)
	checkArchivePacks(t, home)
	checkPolicyList(t, c, "/api/tasks", nil)
	// A stale command cannot create a fresh lock for a deleted item.
	if err := childCLI(t, home, profile, "", "run", ids[0]).Run(); err == nil {
		t.Fatal("deleted Task ran")
	}
	if locks, err := filepath.Glob(filepath.Join(home, "data", "task-locks", "*.lock")); err != nil || len(locks) != 0 {
		t.Fatalf("deleted Task locks: %v, %v", locks, err)
	}
	if n := policyRows(t, db, "SELECT count(*) FROM item_lifetimes"); n != 0 {
		t.Fatalf("remaining list rows: %d", n)
	}
}
