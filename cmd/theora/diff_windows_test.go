package main_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/snapshot"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
	"golang.org/x/sys/windows"
)

func TestConsoleSnapshotRange(t *testing.T) {
	c := startConsole(t)
	project := testdir.New(t)
	work := testdir.New(t)
	repo, err := snapshot.Open(t.Context(), work, filepath.Join(project, "internal.git"), "refs/test", nil)
	if err != nil {
		t.Fatal(err)
	}
	snap := func() string {
		t.Helper()
		id, err := repo.Snapshot(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, filepath.Join(work, "a.txt"), "base\n")
	base := snap()
	writeFile(t, filepath.Join(work, "a.txt"), "new\n")
	piece := snap()
	writeFile(t, filepath.Join(work, "other.txt"), strings.Repeat("long line\n", 32000))
	candidate := snap()
	id, err := c.db.AddTask(work, "main", nil)
	must(err)
	must(c.db.StartTask(id, filepath.Join(project, "runs", id), "refs/test", "work"))
	must(c.db.SaveCheckout(id, map[string]string{"Base": base}, nil))
	must(c.db.StartRound(id, 1))
	must(c.db.StartPiece(id, 1, "p", "desc", false, base))
	must(c.db.FinishPiece(id, "p", "done", piece, nil, nil))
	body := c.check("GET", "/api/tasks/"+id+"/diff", "", "", nil, 200)
	for _, want := range []string{base, piece, `"added":1`, `"deleted":1`} {
		if !strings.Contains(body, want) {
			t.Fatal(body)
		}
	}
	must(c.db.FinishRound(id, 1, store.RoundResult{Snapshot: candidate}))
	c.check("GET", "/api/tasks/"+id+"/diff?piece=missing", "", "", nil, 404)
	c.check("GET", "/api/tasks/"+id+"/diff?piece=", "", "", nil, 404)
	must(c.db.StartPiece(id, 1, "live", "live", false, piece))
	if raw := c.check("GET", "/api/tasks/"+id+"/diff?piece=live", "", "", nil, 200); !strings.Contains(raw, `"end":""`) || !strings.Contains(raw, `"files":[]`) || !strings.Contains(raw, piece) {
		t.Fatal(raw)
	}
	if raw := c.check("GET", "/api/tasks/"+id+"/diff?piece=p&file=a.txt", "", "", nil, 200); !strings.Contains(raw, piece) || !strings.Contains(raw, "+new") || strings.Contains(raw, candidate) {
		t.Fatal(raw)
	}
	data := c.check("GET", "/api/tasks/"+id+"/diff?file=other.txt", "", "", nil, 200)
	var diff struct {
		Patch, Base, End string
		Truncated        bool
	}
	must(json.Unmarshal([]byte(data), &diff))
	if !diff.Truncated || diff.End != candidate || diff.Base != base || len(diff.Patch) > 256<<10 || strings.Contains(diff.Patch, "a/a.txt") {
		t.Fatal("incorrect file patch", len(diff.Patch), diff.Truncated, diff.End)
	}
	c.check("GET", "/api/tasks/"+id+"/diff?file="+url.QueryEscape("../outside"), "", "", nil, 400)
}

func TestConsoleHealthAfterNotificationFailure(t *testing.T) {
	home := testdir.Home(t)
	// A different kernel object type at this name denies CreateEvent.
	key := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(home))))
	name, err := windows.UTF16PtrFromString(fmt.Sprintf("Local\\theora-store-%x", key[:6]))
	if err != nil {
		t.Fatal(err)
	}
	mutex, err := windows.CreateMutex(nil, false, name)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(mutex)
	c := startHomeConsole(t, home)
	db := c.db
	_, err = db.AddTask("repo", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	if db.NotificationError() == nil {
		t.Fatal("missing notification error")
	}
	var health struct {
		OK    bool
		Error string `json:"notification_error"`
	}
	raw := c.check("GET", "/api/health", "", "", nil, 200)
	if err := json.Unmarshal([]byte(raw), &health); err != nil || health.OK || health.Error != db.NotificationError().Error() {
		t.Fatal(raw, err)
	}
}
