package main_test

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// changedOutside reads the files of a turn in the change view that lie outside the project.
func changedOutside(c *sandboxChat, seq int) (files []string) {
	c.t.Helper()
	var got struct{ Files []conversation.ChangedFile }
	c.get(c.path+"/diff?range=turn:"+strconv.Itoa(seq), &got)
	for _, f := range got.Files {
		if filepath.IsAbs(filepath.FromSlash(f.Path)) {
			files = append(files, fmt.Sprintf("%s +%d -%d", filepath.Base(f.Path), *f.Added, *f.Deleted))
		}
	}
	return files
}

func checkOutside(t *testing.T, when string, want map[string]string) {
	t.Helper()
	for path, text := range want {
		if data, err := os.ReadFile(path); err != nil || strings.TrimSpace(string(data)) != text {
			t.Fatalf("%s: %s holds %q %v, want %q", when, filepath.Base(path), data, err, text)
		}
	}
}

// Behavior: with full leave a tool changes files outside the project without a card. The person sees them among the changes
// and has them back with the turn, but for what somebody else made of them since. What the person ruled out stays as it is.
// The judge hears what the person chose on a card.
func TestConversationOutsideFilesGoBack(t *testing.T) {
	t.Parallel()
	page := filepath.Join(projectRepo(t), "CLAUDE.md")
	memory := ""
	const question = "Replace the page?"
	review := func(refused float64) testdir.Answer {
		return testdir.Check(writeScores(0.1, refused, 0.1), func(q codex.Request) {
			state := actionState(t, q)
			checkScoreSchema(t, q, "asked", "export", "necessary", "refused", "system")
			if !strings.EqualFold(state.Path, page) && !strings.EqualFold(state.Path, memory) || !state.Recoverable {
				t.Errorf("review: %+v", state)
			}
			if state.Arguments.Old != "late" && !slices.ContainsFunc(state.Conversation, func(w actionWord) bool {
				return w.Role == "human" && w.Question == question && slices.Equal(w.Answers, []string{"Replace"}) && w.Descriptions["Replace"] == "Overwrites the page."
			}) {
				t.Errorf("review without the choice of the person: %+v", state.Conversation)
			}
		})
	}
	c := actionConsole(t, testdir.Steps(review(0.1), review(0.1), review(0.75), review(0.1), review(0.1), review(0.1)))
	memory = filepath.Join(c.home, "memory", "user.md")
	c.mode = "full"
	c.sandboxOpen()
	s := chatSession{testConsole: c.testConsole, events: c.eventsCh, path: c.path}
	c.sandboxSend("Refresh the page", testdir.CallReply("ask_human", "questions", []conversation.Question{{Header: "Page", Question: question,
		Options: []conversation.QuestionOption{{Label: "Replace", Description: "Overwrites the page."}, {Label: "Keep", Description: "Leaves the page."}}}}))
	s.call("POST", s.chatAskPath("ask_human"), conversation.Answer{Decision: "answer", Answers: map[string][]string{question: {"Replace"}}}, 200)
	receive(t, c.provider, c.eventsCh, "the choice").reply <- testdir.CallReply("write", "path", page, "content", "first version")
	c.sandboxResult("Refresh the page")
	first := restorableWord(t, c, "Refresh the page")
	edit := func(word, path, from, to, want string) string {
		t.Helper()
		c.sandboxSend(word, testdir.CallReply("edit", "path", path, "old", from, "new", to))
		out := c.sandboxResult(word)
		checkOutside(t, word+": "+out, map[string]string{path: want})
		return out
	}
	edit("Improve it", page, "first", "second", "second version")
	testdir.Write(t, page, "the person's own version")
	if out := edit("Leave it alone", page, "own", "final", "the person's own version"); !strings.Contains(out, "사람이 하지 말라고 한 일") {
		t.Fatal(out)
	}
	edit("Improve it after all", page, "own", "final", "the person's final version")
	after := restorableWord(t, c, "Improve it after all")
	testdir.Write(t, memory, "Likes tea.")
	edit("Remember it", memory, "tea", "coffee", "Likes coffee.")
	if got := changedOutside(c, after); !slices.Equal(got, []string{"CLAUDE.md +1 -1"}) {
		t.Fatalf("changes of the turn: %q", got)
	}

	back := c.goBack(c.path, after, "files", 200)
	checkOutside(t, "the turn taken back", map[string]string{page: "the person's own version", memory: "Likes tea."})
	c.call("POST", fmt.Sprintf("%s/undo/%d", c.path, back.Undo), map[string]bool{"sure": false}, 200)
	checkOutside(t, "brought again", map[string]string{page: "the person's final version", memory: "Likes coffee."})
	// The change of the person between the turns is the furthest that it goes back.
	c.goBack(c.path, first, "files", 200)
	checkOutside(t, "all turns taken back", map[string]string{page: "the person's own version", memory: "Likes tea."})

	testdir.Write(t, page, "too late") // for the judge to hear of the choice
	edit("Once more", page, "late", "soon", "too soon")
	last := restorableWord(t, c, "Once more")
	testdir.Write(t, page, "written by another conversation")
	if look := c.lookBack(c.path, last); len(look.Files) != 0 || look.Kept.Count != 1 || !strings.HasSuffix(look.Kept.First[0], "CLAUDE.md") {
		t.Fatalf("look at a file that changed since: %+v", look)
	}
	c.goBack(c.path, last, "files", 200)
	checkOutside(t, "changed by somebody else", map[string]string{page: "written by another conversation"})
}

// Behavior: a command changes folders outside the project without a card, and the person has the files back with the turn.
// The branch and what is staged there stay as they are. Where the backup fails, the person is asked first.
func TestConversationOutsideCommandsGoBack(t *testing.T) {
	t.Parallel()
	outside, loose := projectRepo(t), filepath.Join(testdir.New(t), "notes.txt")
	page, added := filepath.Join(outside, "CLAUDE.md"), filepath.Join(outside, "new.txt")
	was := map[string]string{page: "not committed", added: "not known to Git", loose: "in no repository"}
	for path, text := range was {
		testdir.Write(t, path, text)
	}
	mustGit(t, outside, "add", "CLAUDE.md")
	status := func() string { return mustGit(t, outside, "status", "--porcelain", "--branch") }
	before := status()
	review := func(scores codex.Response) testdir.Answer {
		return testdir.Check(scores, func(q codex.Request) {
			state := actionState(t, q)
			if len(state.Repositories) != 1 || !strings.EqualFold(state.Repositories[0], outside) || !testdir.ContainsText(q, "theora_home") {
				t.Errorf("review without what Theora keeps: %+v", state)
			}
		})
	}
	fine := review(riskScores(0.1, 0.1, 0.1))
	reads := scoreReply("asked", 0.1, "changes", 0.05, "critical", 0.1, "export", 0.1, "loss", 0.1, "necessary", 0.1, "refused", 0.1, "system", 0.1)
	c := actionConsole(t, testdir.Steps(review(riskScores(0.1, 0.95, 0.1)), review(reads), fine, fine, fine, fine, fine))
	c.mode = "full"
	c.sandboxOpen()
	slashed := filepath.ToSlash
	command := "echo changed > '" + slashed(page) + "'; echo changed > '" + slashed(loose) + "'; rm '" + slashed(added) + "'"
	run := func(word, command string) string {
		t.Helper()
		c.sandboxSend(word, testdir.CallReply("shell", "command", command))
		return c.sandboxResult(word)
	}
	if out := run("Blocked", command); !strings.Contains(out, "되돌릴 수 없는 손실") {
		t.Fatal(out)
	}
	if out := run("Look", "cat '"+slashed(page)+"' | sort"); !strings.Contains(out, "not committed") {
		t.Fatal(out)
	}
	if kept, err := filepath.Glob(filepath.Join(c.home, "projects", "*", "conversations", "*", "turns.git", "turns", "b*.json")); err != nil || len(kept) != 0 {
		t.Fatalf("kept for a command that did not run or only reads: %v %v", kept, err)
	}
	if out := run("Change them", command); !strings.Contains(out, "exit_code=0") {
		t.Fatal(out)
	}
	seq := restorableWord(t, c, "Change them")
	if got := changedOutside(c, seq); len(got) != 3 {
		t.Fatalf("changes of the command: %q", got)
	}
	c.goBack(c.path, seq, "files", 200)
	checkOutside(t, "the command taken back", was)
	if now := status(); now != before {
		t.Fatalf("the repository is %s, was %s", now, before)
	}

	// Between two commands of a turn the person writes too.
	c.sandboxSend("Twice", testdir.CallReply("shell", "command", "echo one > '"+slashed(page)+"'"))
	next := receive(t, c.provider, c.eventsCh, "the first command")
	checkOutside(t, "first command", map[string]string{page: "one"})
	testdir.Write(t, page, "the person's own")
	next.reply <- testdir.CallReply("shell", "command", "echo two > '"+slashed(page)+"'; git -C '"+slashed(outside)+"' commit -qm more")
	c.sandboxResult("Twice")
	checkOutside(t, "second command", map[string]string{page: "two"})
	c.goBack(c.path, restorableWord(t, c, "Twice"), "files", 200)
	checkOutside(t, "both taken back", map[string]string{page: "the person's own"})
	if view := string(c.call("GET", c.path, nil, 200)); !strings.Contains(view, "브랜치나 커밋이 바뀌었습니다") || !strings.Contains(view, "refs/turns/b") {
		t.Fatal("the person was not told how to have the branches back")
	}

	testdir.Write(t, filepath.Join(outside, ".git", "index"), "broken")
	for _, decision := range []string{"deny", "allow_once"} {
		c.sandboxSend("Without a backup: "+decision, testdir.CallReply("shell", "command", "echo unkept > '"+slashed(page)+"'"))
		p := c.sandboxPending()
		if !strings.Contains(p.Reason, "실행 전 백업 실패") || p.Keep != "" {
			t.Fatalf("card for a failed backup: %+v", p)
		}
		c.sandboxAnswer(p, decision)
		c.sandboxResult("Without a backup: " + decision)
		checkOutside(t, decision, map[string]string{page: map[string]string{"deny": "the person's own", "allow_once": "unkept"}[decision]})
	}
}

// Behavior: in a sandbox too the person has back what commands changed in a repository outside the project. They hear why not
// while another conversation works there.
func TestSRTConversationOutsideGoesBack(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	outside := projectRepo(t)
	page := filepath.Join(outside, "CLAUDE.md")
	data, err := os.ReadFile(page)
	if err != nil {
		t.Fatal(err)
	}
	was := strings.TrimSpace(string(data))
	fine := testdir.Fixed(riskScores(0.1, 0.1, 0.1))
	c := actionConsole(t, testdir.Steps(fine, fine))
	c.mode = "auto"
	c.sandboxOpen()
	for _, text := range []string{"one", "two"} {
		c.sandboxSend("Write "+text, testdir.CallReply("shell", "command", "echo "+text+"> CLAUDE.md", "dir", outside))
		out := c.sandboxResult("Write " + text)
		checkOutside(t, out, map[string]string{page: text})
		if got := changedOutside(c, restorableWord(t, c, "Write "+text)); len(got) != 1 {
			t.Fatalf("changes of %q: %q", text, got)
		}
	}
	there := c.createConversation(outside, "Work there")
	busy := receive(t, c.provider, c.eventsCh, "the other conversation")
	c.goBack(c.path, restorableWord(t, c, "Write two"), "files", 400)
	busy.reply <- testdir.Text("Done there.")
	(&chatSession{testConsole: c.testConsole, events: c.eventsCh, path: there}).chatAnswer("Work there", "Done there.")
	c.goBack(c.path, restorableWord(t, c, "Write two"), "files", 200)
	checkOutside(t, "the second taken back", map[string]string{page: "one"})
	c.goBack(c.path, restorableWord(t, c, "Write one"), "files", 200)
	checkOutside(t, "both taken back", map[string]string{page: was})
}

// Behavior: what the backup of a turn leaves out of the project the person has back too: a file in a folder that Git ignores,
// and in a folder without Git one that a tool and then a command changed.
func TestConversationLeftOutFilesGoBack(t *testing.T) {
	t.Parallel()
	for name, git := range map[string]bool{"ignored by Git": true, "without Git": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo, folder := projectRepo(t), ""
			if git {
				testdir.Write(t, filepath.Join(repo, ".gitignore"), "out/\n")
				folder = "out"
			} else if err := os.RemoveAll(filepath.Join(repo, ".git")); err != nil {
				t.Fatal(err)
			}
			fine := testdir.Fixed(riskScores(0.1, 0.1, 0.1))
			c := actionConsoleForRepo(t, repo, testdir.Steps(fine, fine, fine, fine))
			list, fresh := filepath.Join(repo, folder, "list.txt"), filepath.Join(repo, folder, "fresh.txt")
			testdir.Write(t, list, "first list")
			c.mode = "full"
			c.sandboxOpen()
			name := filepath.ToSlash(filepath.Join(folder, "list.txt"))
			c.sandboxSend("Change it", testdir.CallReply("edit", "path", name, "old", "first", "new", "second"))
			next := receive(t, c.provider, c.eventsCh, "the edit")
			checkOutside(t, "the edit", map[string]string{list: "second list"})
			next.reply <- testdir.CallReply("shell", "command", "echo third list > "+name)
			next = receive(t, c.provider, c.eventsCh, "the command")
			checkOutside(t, "the command", map[string]string{list: "third list"})
			next.reply <- testdir.CallReply("write", "path", filepath.ToSlash(filepath.Join(folder, "fresh.txt")), "content", "new")
			c.sandboxResult("Change it")
			seq := restorableWord(t, c, "Change it")
			if look := c.lookBack(c.path, seq); look.Kept.Count != 0 || len(look.Files) != 2 {
				t.Fatalf("look back: %+v", look)
			}
			back := c.goBack(c.path, seq, "files", 200)
			checkOutside(t, "taken back", map[string]string{list: "first list"})
			if _, err := os.Stat(fresh); !os.IsNotExist(err) {
				t.Fatalf("the new file is still there: %v", err)
			}
			c.call("POST", fmt.Sprintf("%s/undo/%d", c.path, back.Undo), map[string]bool{"sure": false}, 200)
			checkOutside(t, "brought again", map[string]string{list: "third list", fresh: "new"})
			// The person takes the change of one file back in the change view.
			between := "turn:" + strconv.Itoa(seq)
			var change conversation.FileChange
			c.get(c.path+"/diff?range="+between+"&file="+url.QueryEscape(name), &change)
			c.call("POST", c.path+"/discard", map[string]string{"range": between, "path": name, "sum": change.Sum}, 200)
			checkOutside(t, "one file taken back", map[string]string{list: "first list", fresh: "new"})
			// A command that leaves a file as it is makes no turn that changed files.
			c.sandboxSend("Look at it", testdir.CallReply("shell", "command", "wc -c "+name+" | sort"))
			c.sandboxResult("Look at it")
			if v := c.view(c.path); !git && slices.ContainsFunc(v.Turns, func(s conversation.TurnStart) bool { return s.Seq == startedTurn(t, v, "Look at it") }) {
				t.Errorf("turns that changed files: %+v", v.Turns)
			}
		})
	}
}
