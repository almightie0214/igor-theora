package main_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// writePages fills more files of a project than a person takes changes back that are kept.
func writePages(t *testing.T, repo, text string) {
	t.Helper()
	for i := range 31 {
		testdir.Write(t, filepath.Join(repo, "pages", fmt.Sprintf("%d.txt", i)), text)
	}
}

// stopHook ends a commit while its hook has put aside what the person wrote, as hooks do that check only what is staged.
// The person can bring all of it back, also after they took another change back.
func (s *chatSession) stopHook(repo, path, mine string) {
	s.t.Helper()
	hook := filepath.Join(repo, ".git", "hooks", "pre-commit")
	testdir.Write(s.t, hook, "#!/bin/sh\ngit checkout -- .\necho put aside\nsleep 60\n")
	defer os.Remove(hook)
	if err := os.Chmod(hook, 0755); err != nil {
		s.t.Fatal(err)
	}
	writePages(s.t, repo, "my words")
	var list struct{ Next conversation.NextCommit }
	s.get(s.path+"/diff?range=work", &list)
	ended := make(chan error, 1)
	go func() {
		_, err := s.request("POST", s.path+"/commit", map[string]any{"message": "stopped", "sum": list.Next.Sum}, 200)
		ended <- err
	}()
	waitConsole(s.t, s.events, "the hook", func() bool {
		// Git may fail to read a file that the hook is writing.
		out, err := s.request("GET", s.path+"/diff?range=work", nil, 200)
		return err == nil && json.Unmarshal(out, &list) == nil && list.Next.Running != nil && *list.Next.Running == "put aside"
	})
	s.call("POST", s.path+"/commit/stop", nil, 200)
	if err := <-ended; err != nil {
		s.t.Fatal(err)
	}
	const page = "pages/0.txt"
	testdir.Write(s.t, filepath.Join(repo, page), "taken back")
	var change conversation.ChangedFile
	s.get(s.path+"/diff?range=work&file="+page, &change)
	s.call("POST", s.path+"/discard", map[string]any{"range": "work", "path": page, "sum": change.Sum}, 200)
	var kept struct{ Undos []conversation.Undo }
	s.get(s.path+"/undo", &kept)
	for _, undo := range kept.Undos[1:] {
		s.call("POST", fmt.Sprintf("%s/undo/%d", s.path, undo.N), map[string]any{}, 200)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != mine {
		s.t.Errorf("brought back: %v\n%s", err, got)
	}
	if out, err := testdir.Git(repo, "diff", "--name-only", "--", "pages"); err != nil || len(strings.Fields(out)) != 31 {
		s.t.Errorf("brought back of the pages: %v\n%s", err, out)
	}
	if out, err := testdir.Git(repo, "checkout", "--", "pages"); err != nil {
		s.t.Fatal(out, err)
	}
}

// runNothing stages a file in a repository that takes its hooks and some settings from files a model may write, and opens
// its changes. Neither may start a program.
func (s *chatSession) runNothing(repo string) {
	s.t.Helper()
	ran := filepath.Join(testdir.New(s.t), "ran")
	program := "echo ran >> '" + filepath.ToSlash(ran) + "'"
	hook := filepath.Join(repo, ".husky", "_", "post-index-change")
	testdir.Write(s.t, hook, "#!/bin/sh\n"+program+"\n")
	testdir.Write(s.t, filepath.Join(repo, ".gitattributes"), "*.txt filter=model\n")
	if err := os.Chmod(hook, 0755); err != nil {
		s.t.Fatal(err)
	}
	for _, setting := range [][]string{{"core.hooksPath", ".husky/_"}, {"include.path", "../.gitconfig"}} {
		if out, err := testdir.Git(repo, append([]string{"config"}, setting...)...); err != nil {
			s.t.Fatal(out, err)
		}
	}
	const name = ".gitattributes"
	var file conversation.ChangedFile
	s.get(s.path+"/diff?range=work&file="+name, &file)
	s.call("POST", s.path+"/stage", map[string]any{"range": "work", "path": name, "sum": file.Sum, "on": true}, 200)
	testdir.Write(s.t, filepath.Join(repo, ".gitconfig"), "[filter \"model\"]\n\tclean = \""+program+"; cat\"\n")
	testdir.Write(s.t, filepath.Join(repo, "book.txt"), "filtered")
	s.call("GET", s.path+"/diff?range=work", nil, 400)
	if out, err := os.ReadFile(ran); !errors.Is(err, os.ErrNotExist) {
		s.t.Errorf("a program from the folder: %v\n%s", err, out)
	}
}

// keepIgnored tries a branch that has a file of its own where the person keeps the only copy of one that Git ignores.
func (s *chatSession) keepIgnored(repo string) {
	s.t.Helper()
	now, err := testdir.Git(repo, "branch", "--show-current")
	if err != nil {
		s.t.Fatal(err)
	}
	const mine = "my only copy"
	key := filepath.Join(repo, "key.env")
	testdir.Write(s.t, key, "long ago")
	for _, args := range [][]string{{"switch", "-c", "old"}, {"add", "key.env"}, {"commit", "-m", "with the key"}, {"switch", strings.TrimSpace(now)}} {
		if out, err := testdir.Git(repo, args...); err != nil {
			s.t.Fatal(out, err)
		}
	}
	testdir.Write(s.t, filepath.Join(repo, ".git", "info", "exclude"), "*.env\n")
	testdir.Write(s.t, key, mine)
	s.call("POST", "/api/projects/branch", map[string]any{"repo": repo, "name": "old"}, 400)
	if got, err := os.ReadFile(key); err != nil || string(got) != mine {
		s.t.Errorf("written over: %q %v", got, err)
	}
}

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
	writePages(t, repo, "printed")
	git("add", name, "pages")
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
	s.stopHook(repo, filepath.Join(repo, name), both)
	commit(200)
	if got := git("show", "HEAD:"+name) + "\n"; got != book("line 3", "chosen now") {
		t.Errorf("committed:\n%s", got)
	}
	if left, err := os.ReadFile(filepath.Join(repo, name)); err != nil || string(left) != both {
		t.Errorf("left in the folder: %v\n%s", err, left)
	}

	// With nothing staged it takes the changes that the screen lists, and no repository of another that lies in the folder.
	if err := testdir.Seed(filepath.Join(repo, "refs"), map[string]string{"theirs.txt": "theirs"}); err != nil {
		t.Fatal(err)
	}
	read("/diff?range=work", &list)
	commit(200)
	if got := git("show", "--format=", "--name-only", "HEAD"); got != name || !slices.Equal(list.Next.Apart, []string{"refs/"}) {
		t.Errorf("committed %q, left out %q", got, list.Next.Apart)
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
	s.keepIgnored(repo)
	if busy := change(); busy != 0 || git("branch", "--show-current") != "draft" {
		t.Errorf("not switched, %d at work", busy)
	}
	s.runNothing(repo)
}
