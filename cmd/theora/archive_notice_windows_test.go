package main_test

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/testdir"
	"golang.org/x/sys/windows"
)

// Break an oplock during grant cleanup or, after that, while reading what was said.
func pauseArchive(t *testing.T, c *testConsole, path, file string, want int, text string) (resume, checkResult func()) {
	t.Helper()
	h, err := windows.CreateFile(windows.StringToUTF16Ptr(file), windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		t.Fatal(err)
	}
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		windows.CloseHandle(h)
		t.Fatal(err)
	}
	op := &windows.Overlapped{HEvent: event}
	var pin runtime.Pinner
	pin.Pin(op)
	resume = sync.OnceFunc(func() {
		if err := windows.CloseHandle(h); err != nil {
			t.Error(err)
		}
		windows.CloseHandle(event)
		pin.Unpin()
	})
	t.Cleanup(resume)
	const requestLevelOneOplock = 0x90000
	if err := windows.DeviceIoControl(h, requestLevelOneOplock, nil, 0, nil, 0, nil, op); err != windows.ERROR_IO_PENDING {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), "POST", c.base+path+"/archive", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", c.base)
	done := make(chan error, 1)
	go func() {
		resp, err := c.client.Do(req)
		if err == nil {
			defer resp.Body.Close()
			body, readErr := io.ReadAll(resp.Body)
			if readErr != nil || resp.StatusCode != want || !strings.Contains(string(body), text) {
				err = fmt.Errorf("archive: %d %s %v", resp.StatusCode, body, readErr)
			}
		}
		done <- err
	}()
	err = waitWindowsEvent(c.activity, func(ms uint32) (bool, error) {
		state, err := windows.WaitForSingleObject(event, ms)
		if state == uint32(windows.WAIT_TIMEOUT) {
			return false, windows.WAIT_TIMEOUT
		}
		return state == windows.WAIT_OBJECT_0, err
	})
	if err != nil {
		t.Fatalf("waiting for archive read: %v", err)
	}
	return resume, func() {
		t.Helper()
		if err, _, idle := waitProcessEvent(c.activity, done, 30*time.Second); idle != nil {
			t.Fatal(idle)
		} else if err != nil {
			t.Fatal(err)
		}
	}
}

func TestSRTTaskNoticeDuringArchive(t *testing.T) {
	t.Parallel()
	t.Run("archive conflict", func(t *testing.T) {
		t.Parallel()
		testdir.SRT(t)
		checkNoticeDuringArchive(t, false)
	})
	t.Run("wake error after publication", func(t *testing.T) {
		t.Parallel()
		testdir.SRT(t)
		checkNoticeDuringArchive(t, true)
	})
}

func checkNoticeDuringArchive(t *testing.T, publish bool) {
	t.Helper()
	j := consoleNewJob(t)
	provider := make(chatProvider)
	lines := make(chan string, 32)
	c := launchConsole(t, j.home, j.profile, testdir.ModelServer(t, provider.chatServe), lines)
	events := c.events(t.Context(), "")
	first, second := openArchiveChats(t, j, c, provider, events)
	// An ACL restore can open the file and break the oplock before the
	// archive reaches it. Let the worker exit with the repository grant
	// still held, so the archive itself triggers the break.
	c.goBack(first, startedTurn(t, c.view(first), "Use this repository."), "talk", 200)
	waitBoxes(t, j.home, j.profile, 0)
	testdir.CheckKeptRepo(t, j.repo)
	id := filepath.Base(first)
	file := oneArchivePath(t, j.home, "projects", "*", "conversations", id, "transcript.jsonl")
	want, text := http.StatusBadRequest, "not now"
	db := policyDB(t, j.home)
	if publish {
		file = oneArchivePath(t, j.home, "data", "sandbox-records", "repos-*.json")
		want, text = http.StatusOK, `"sides":0`
	} else if _, err := db.Exec(`CREATE TRIGGER refuse_archive BEFORE UPDATE OF archived_at ON item_lifetimes BEGIN SELECT raise(ABORT,'not now'); END`); err != nil {
		t.Fatal(err)
	}
	resume, checkResult := pauseArchive(t, c, first, file, want, text)
	defer resume()
	if !publish {
		testdir.CheckGrants(t, []string{j.repo})
	}
	j.finish()
	live := receive(t, provider, events, "live conversation report")
	if !testdir.ContainsText(live.input, "Keep this chat live") {
		t.Fatal("archiving session woke early")
	}
	live.reply <- testdir.Text("Published")
	c.waitReply(events, second, "Published")
	if publish {
		checkDeferredWakeError(t, db, id, lines, resume, checkResult, events)
		c.waitPack(id)
		testdir.CheckGrants(t, []string{j.repo})
		return
	}
	resume()
	checkResult()
	if _, err := db.Exec("DROP TRIGGER refuse_archive"); err != nil {
		t.Fatal(err)
	}
	deferred := receive(t, provider, events, "deferred Task report")
	if !testdir.ContainsText(deferred.input, j.id+" 반영됨") {
		t.Fatal("lost notice after archive conflict")
	}
	deferred.reply <- testdir.CallReply("shell", "command", "echo ready")
	checkArchiveWrite(t, c, first, j.repo, provider, events)
	c.call("POST", first+"/archive", nil, 200)
	c.waitPack(id)
	testdir.CheckGrants(t, []string{j.repo})
}

func openArchiveChats(t *testing.T, j *consoleJob, c *testConsole, provider chatProvider, events consoleEvents) (string, string) {
	t.Helper()
	link := func(title string) string {
		t.Helper()
		var created struct{ ID string }
		c.listChatModels()
		data := c.call("POST", "/api/conversations", map[string]any{"model": modelTarget("openai", "chat"), "project": j.repo, "task": j.id, "text": title, "mode": "auto"}, 200)
		if err := json.Unmarshal(data, &created); err != nil {
			t.Fatal(err)
		}
		path := "/api/conversations/" + created.ID
		receive(t, provider, events, "initial question").reply <- testdir.Text("Ready")
		c.waitReply(events, path, "Ready")
		return path
	}
	first, second := link("Archive this chat"), link("Keep this chat live")
	c.sendMessage(first, "Use this repository.")
	receive(t, provider, events, "shell request").reply <- testdir.CallReply("shell", "command", "echo ready")
	checkArchiveWrite(t, c, first, j.repo, provider, events)
	return first, second
}

func checkArchiveWrite(t *testing.T, c *testConsole, path, repo string, provider chatProvider, events consoleEvents) {
	t.Helper()
	reply := receive(t, provider, events, "shell reply")
	if out := testdir.ToolOutput(reply.input, ""); !strings.Contains(out, "exit_code=0") {
		t.Fatal(out)
	}
	testdir.CheckKeptRepo(t, repo)
	reply.reply <- testdir.Text("Checked.")
	c.waitReply(events, path, "Checked.")
}

// The archive reads the tables directly. Only the deferred lookup of the
// live conversation needs the list view. Use this test's private database.
func checkDeferredWakeError(t *testing.T, db *sql.DB, id string, lines <-chan string, resume, checkResult func(), events consoleEvents) {
	t.Helper()
	var view string
	if err := db.QueryRow("SELECT sql FROM sqlite_schema WHERE type='view' AND name='conversation_list'").Scan(&view); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("DROP VIEW conversation_list"); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := db.Exec(view); err != nil {
			t.Error(err)
		}
	}()
	resume()
	checkResult()
	for {
		line := receive(t, lines, events, "deferred wake diagnostic")
		if strings.Contains(line, id+" 보관 후 미뤄 둔 Task 결과 보고 시작 실패:") && strings.Contains(line, "conversation_list") {
			return
		}
	}
}
