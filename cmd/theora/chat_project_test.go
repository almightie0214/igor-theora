package main_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behavior 8: asking for a phrase in the project gets an answer naming the file that contains it.
func TestChatFindPhrase(t *testing.T) {
	t.Parallel()
	repo := chatRepo(t)
	testdir.Write(t, filepath.Join(repo, "notes", "release.txt"), "The proof uses spruce ink.")
	const q = "Where is spruce ink mentioned?"
	s := chatStart(t, repo, func(_ *http.Request, req codex.Request) (codex.Response, error) {
		last := chatLast(req)
		if last.Text == q {
			return testdir.TaskReply(testdir.TaskCall("search", "pattern", "spruce ink")), nil
		}
		if last.Kind == "function_call_output" {
			for line := range strings.SplitSeq(last.Output, "\n") {
				path, _, ok := strings.Cut(line, ":")
				if ok && strings.Contains(line, "spruce ink") {
					return chatText("Look in " + path), nil
				}
			}
		}
		return chatText("No match."), nil
	})
	s.chatSend(q)
	s.chatAnswer(q, "notes/release.txt")
}

// Behavior 9: requested edits change the project file and stale edits report failure while preserving the user's change.
func TestChatEditFile(t *testing.T) {
	t.Parallel()
	repo := chatRepo(t)
	const name = "cover.txt"
	path := filepath.Join(repo, name)
	testdir.Write(t, path, "blue cover")
	provider := make(chatProvider)
	s := chatStart(t, repo, provider.chatServe)
	s.call("PUT", s.path+"/mode", map[string]string{"mode": "edit"}, 200)
	edit := func(old, next string) codex.Response {
		return testdir.TaskReply(testdir.TaskCall("edit", "path", name, "old", old, "new", next))
	}
	checkFile := func(want string) {
		t.Helper()
		got, err := os.ReadFile(path)
		if err != nil || string(got) != want {
			t.Fatalf("cover = %q, want %q: %v", got, want, err)
		}
	}
	const first = "Change the blue cover to green."
	s.chatSend(first)
	provider.chatNext(t).reply <- edit("blue", "green")
	provider.chatNext(t).reply <- chatText("Done.")
	s.chatFinish(first)
	checkFile("green cover")
	const second = "Change the green cover to yellow."
	s.chatSend(second)
	pending := provider.chatNext(t)
	testdir.Write(t, path, "hand-painted cover")
	pending.reply <- edit("green", "yellow")
	result := provider.chatNext(t)
	if strings.Contains(chatLast(result.input).Output, "error:") {
		result.reply <- chatText("The edit failed.")
	} else {
		result.reply <- chatText("Done.")
	}
	s.chatAnswer(second, "failed")
	checkFile("hand-painted cover")
}

// Behavior 13: after a long conversation is compacted, an answer still follows the earlier instruction.
func TestChatRecallAfterCompaction(t *testing.T) {
	t.Parallel()
	const rule = "Always sign proofs in violet."
	const question = "What ink should I sign with?"
	const remembered = "Proof signatures use violet ink."
	home, profile := testdir.Home(t)
	chatConfig(t, home, profile)
	settings, err := config.ReadRoles(home)
	if err != nil {
		t.Fatal(err)
	}
	for _, targets := range settings.All() {
		for i := range targets {
			targets[i].ContextWindow = 2000
		}
	}
	if err := config.SaveRoles(home, settings); err != nil {
		t.Fatal(err)
	}
	review := "Review the accumulated proofs.\n" + strings.Repeat("One linen cover and two folded sheets per copy.\n", 180)
	s := chatOpen(t, home, profile, chatRepo(t), func(_ *http.Request, req codex.Request) (codex.Response, error) {
		last := chatLast(req)
		switch {
		case strings.Contains(last.Text, "작업 메모를 JSON") && chatContains(req, "user", rule):
			return chatText(`{"plan":"","remaining":[],"findings":[],"blockers":[],"discarded":[],"decisions":["Proof signatures use violet ink."],"title":"Proofs","decision":"Ink selected","history":"The editor chose a signature ink.","instructions":[]}`), nil
		case last.Text == review:
			res := chatText("Review complete.")
			res.Usage.Input = 1850
			return res, nil
		case last.Text == question:
			for _, item := range req.Items {
				if strings.Contains(item.Text, remembered) {
					return chatText("Use violet."), nil
				}
			}
			return chatText("No signature decision available."), nil
		}
		return chatText("Understood."), nil
	})
	s.chatSend(rule)
	s.chatFinish(rule)
	s.chatSend(review)
	s.chatFinish(review)
	s.chatSend(question)
	s.chatAnswer(question, "violet")
}

// Behavior 17: a new conversation answers using the preference remembered for that project.
func TestChatRememberPreference(t *testing.T) {
	t.Parallel()
	repo := chatRepo(t)
	other := chatRepo(t)
	const linen = "Use linen covers."
	const paper = "Use paper covers."
	const remember = "Remember the project preference: "
	const question = "What covers do we prefer here?"
	s := chatStart(t, repo, func(_ *http.Request, req codex.Request) (codex.Response, error) {
		last := chatLast(req)
		if preference, ok := strings.CutPrefix(last.Text, remember); ok {
			for _, item := range req.Items {
				for line := range strings.SplitSeq(item.Text, "\n") {
					if path, ok := strings.CutPrefix(line, "프로젝트 기억 경로 "); ok {
						return testdir.TaskReply(testdir.TaskCall("write", "path", path, "content", preference)), nil
					}
				}
			}
		}
		if last.Text == question {
			for _, item := range req.Items {
				if strings.Contains(item.Text, paper) {
					return chatText("Paper covers."), nil
				}
				if strings.Contains(item.Text, linen) {
					return chatText("Linen covers."), nil
				}
			}
		}
		return chatText("Ready."), nil
	})
	s.chatSend(remember + linen)
	s.chatFinish(remember + linen)
	s.path = s.createConversation(other, remember+paper)
	s.chatFinish(remember + paper)
	s.path = s.createConversation(repo, question)
	s.chatAnswer(question, "Linen")
}
