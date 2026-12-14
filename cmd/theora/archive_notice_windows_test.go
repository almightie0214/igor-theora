package main_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
	"golang.org/x/sys/windows"
)

// Hold a real file open until the archiver tries to read it. At that
// point the session has ended and the rows for the pack have been read.
func pauseArchive(t *testing.T, c *testConsole, path, file string) (resume func(), result <-chan error) {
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
			if readErr != nil || resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(body), "보관 중 자료가 바뀜") {
				err = fmt.Errorf("archive: %d %s %v", resp.StatusCode, body, readErr)
			}
		}
		done <- err
	}()
	if state, err := windows.WaitForSingleObject(event, 30000); err != nil || state != windows.WAIT_OBJECT_0 {
		t.Fatalf("waiting for archive read: %v %v", state, err)
	}
	return resume, done
}

func TestSRTTaskNoticeDuringArchive(t *testing.T) {
	testdir.SRT(t)
	j := consoleNewJob(t)
	provider := make(chatProvider)
	c := startConsole(t, j.home, j.profile, testdir.ModelServer(t, provider.chatServe))
	events := c.events(t.Context(), "")
	link := func(title string) string {
		t.Helper()
		var created struct{ ID string }
		data := c.call("POST", "/api/conversations", map[string]string{"repo": j.repo, "task": j.id, "text": title, "mode": "auto"}, 200)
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
	id := filepath.Base(first)
	dir := oneArchivePath(t, j.home, "projects", "*", "conversations", id)
	attachment := filepath.Join(dir, "files", "page.txt")
	testdir.Write(t, attachment, "page")
	resume, archived := pauseArchive(t, c, first, attachment)
	defer resume()
	testdir.CheckGrants(t, []string{j.repo})
	j.finish()
	live := receive(t, provider, events, "live conversation report")
	if !testdir.ContainsText(live.input, "Keep this chat live") {
		t.Fatal("archiving session woke early")
	}
	live.reply <- testdir.Text("Published")
	c.waitReply(events, second, "Published")
	var rows []store.Conversation
	c.get("/api/conversations", &rows)
	for _, row := range rows {
		if row.ID == id && row.SessionActive {
			t.Fatal("session restarted while being archived")
		}
	}
	resume()
	if err := receive(t, archived, events, "archive conflict"); err != nil {
		t.Fatal(err)
	}
	deferred := receive(t, provider, events, "deferred Task report")
	if !testdir.ContainsText(deferred.input, j.id+" 착륙") {
		t.Fatal("lost notice after archive conflict")
	}
	deferred.reply <- testdir.CallReply("shell", "command", "echo ready")
	checkArchiveWrite(t, c, first, j.repo, provider, events)
	c.call("POST", first+"/archive", nil, 200)
	checkArchivePacks(t, j.home, id)
	testdir.CheckGrants(t, []string{j.repo})
}

func checkArchiveWrite(t *testing.T, c *testConsole, path, repo string, provider chatProvider, events <-chan consoleEvent) {
	t.Helper()
	reply := receive(t, provider, events, "shell reply")
	if out := testdir.ToolOutput(reply.input, ""); !strings.Contains(out, "exit_code=0") {
		t.Fatal(out)
	}
	testdir.CheckKeptRepo(t, repo)
	reply.reply <- testdir.Text("Checked.")
	c.waitReply(events, path, "Checked.")
}
