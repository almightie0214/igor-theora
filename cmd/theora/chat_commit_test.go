package main_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// A commit holds what the person chose and nothing else, and no branch is switched under a model at work.
func TestChatCommit(t *testing.T) {
	t.Parallel()
	repo := projectRepo(t)
	const name = "book.txt"
	book := func(third, thirtieth string) string {
		lines := make([]string, 40)
		for i := range lines {
			lines[i] = fmt.Sprintf("line %d", i+1)
		}
		lines[2], lines[29] = third, thirtieth
		return strings.Join(lines, "\n") + "\n"
	}
	git := func(args ...string) string {
		t.Helper()
		out, err := testdir.Git(repo, args...)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(out)
	}
	testdir.Write(t, filepath.Join(repo, name), book("line 3", "line 30"))
	git("add", name)
	git("commit", "-m", "the book")
	provider := make(chatProvider)
	s := chatControlled(t, repo, provider)
	both := book("chosen for later", "chosen now")
	testdir.Write(t, filepath.Join(repo, name), both)

	read := func(address string, dst any) {
		t.Helper()
		if err := json.Unmarshal(s.call("GET", s.path+address, nil, 200), dst); err != nil {
			t.Fatal(err)
		}
	}
	var file conversation.ChangedFile
	read("/diff?range=work&file="+name, &file)
	s.call("POST", s.path+"/stage", map[string]any{"range": "work", "path": name, "hunk": 1, "sum": file.Sum, "on": true}, 200)
	var list struct{ Next conversation.NextCommit }
	read("/diff?range=work", &list)
	commit := func(want int) {
		t.Helper()
		s.call("POST", s.path+"/commit", map[string]any{"message": "half of it", "sum": list.Next.Sum}, want)
	}
	last := git("rev-parse", "HEAD")
	git("update-index", "--cacheinfo", "100644,"+git("rev-parse", "HEAD:"+name)+","+name)
	if commit(409); git("rev-parse", "HEAD") != last {
		t.Error("committed something other than what the screen showed")
	}
	s.call("POST", s.path+"/stage", map[string]any{"range": "work", "path": name, "hunk": 1, "sum": file.Sum, "on": true}, 200)
	commit(200)
	if got := git("show", "HEAD:"+name) + "\n"; got != book("line 3", "chosen now") {
		t.Errorf("committed:\n%s", got)
	}
	if left, err := os.ReadFile(filepath.Join(repo, name)); err != nil || string(left) != both {
		t.Errorf("left in the folder: %v\n%s", err, left)
	}

	const question = "Who wrote the book?"
	s.sendMessage(s.path, question)
	pending := receive(t, provider, s.events, "conversation request")
	branch := git("branch", "--show-current")
	change := func() (busy int) {
		t.Helper()
		var refused struct{ Busy []conversation.AtWork }
		if err := json.Unmarshal(s.call("POST", "/api/projects/branch", map[string]any{"repo": repo, "name": "draft", "create": true}, 200), &refused); err != nil {
			t.Fatal(err)
		}
		return len(refused.Busy)
	}
	if busy := change(); busy != 1 || git("branch", "--show-current") != branch {
		t.Errorf("switched under %d at work", busy)
	}
	pending.reply <- testdir.Text("The editor.")
	s.chatFinish(question)
	if busy := change(); busy != 0 || git("branch", "--show-current") != "draft" {
		t.Errorf("not switched, %d at work", busy)
	}
}
