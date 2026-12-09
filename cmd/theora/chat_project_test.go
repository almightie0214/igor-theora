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
func TestSRTChatFindPhrase(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	repo := projectRepo(t)
	testdir.Write(t, filepath.Join(repo, "notes", "release.txt"), "The proof uses spruce ink.")
	const q = "Where is spruce ink mentioned?"
	s := chatStart(t, repo, func(_ *http.Request, req codex.Request) (codex.Response, error) {
		last := testdir.LastItem(req)
		if last.Text == q {
			return testdir.CallReply("search", "pattern", "spruce ink"), nil
		}
		if last.Kind == "function_call_output" {
			for line := range strings.SplitSeq(last.Output, "\n") {
				path, _, ok := strings.Cut(line, ":")
				if ok && strings.Contains(line, "spruce ink") {
					return testdir.Text("Look in " + path), nil
				}
			}
		}
		return testdir.Text("No match."), nil
	})
	s.sendMessage(s.path, q)
	s.chatAnswer(q, "notes/release.txt")
}

// Behavior 9: requested edits change the project file and stale edits report failure while preserving the user's change.
func TestSRTChatEditFile(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	repo := projectRepo(t)
	const name = "cover.txt"
	path := filepath.Join(repo, name)
	testdir.Write(t, path, "blue cover")
	provider := make(chatProvider)
	s := chatStart(t, repo, provider.chatServe)
	s.call("PUT", s.path+"/mode", map[string]string{"mode": "edit"}, 200)
	edit := func(old, next string) codex.Response {
		return testdir.CallReply("edit", "path", name, "old", old, "new", next)
	}
	checkFile := func(want string) {
		t.Helper()
		got, err := os.ReadFile(path)
		if err != nil || string(got) != want {
			t.Fatalf("cover = %q, want %q: %v", got, want, err)
		}
	}
	const first = "Change the blue cover to green."
	s.sendMessage(s.path, first)
	receive(t, provider, s.events, "conversation request").reply <- edit("blue", "green")
	receive(t, provider, s.events, "conversation request").reply <- testdir.Text("Done.")
	s.chatFinish(first)
	checkFile("green cover")
	const second = "Change the green cover to yellow."
	s.sendMessage(s.path, second)
	pending := receive(t, provider, s.events, "conversation request")
	testdir.Write(t, path, "hand-painted cover")
	pending.reply <- edit("green", "yellow")
	result := receive(t, provider, s.events, "conversation request")
	if strings.Contains(testdir.LastItem(result.input).Output, "error:") {
		result.reply <- testdir.Text("The edit failed.")
	} else {
		result.reply <- testdir.Text("Done.")
	}
	s.chatAnswer(second, "failed")
	checkFile("hand-painted cover")
}

// Behavior 13: after a long conversation is compacted, an answer still follows the earlier instruction.
func TestSRTChatRecallAfterCompaction(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	const rule = "Always sign proofs in violet."
	const question = "What ink should I sign with?"
	const remembered = "Proof signatures use violet ink."
	home, profile := configuredHome(t)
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
	s := chatOpen(t, home, profile, projectRepo(t), func(_ *http.Request, req codex.Request) (codex.Response, error) {
		last := testdir.LastItem(req)
		switch {
		case strings.Contains(last.Text, "작업 메모를 JSON") && testdir.HasMessage(req, "user", rule):
			return testdir.Text(`{"plan":"","remaining":[],"findings":[],"blockers":[],"discarded":[],"decisions":["Proof signatures use violet ink."],"title":"Proofs","decision":"Ink selected","history":"The editor chose a signature ink.","instructions":[]}`), nil
		case last.Text == review:
			res := testdir.Text("Review complete.")
			res.Usage.Input = 1850
			return res, nil
		case last.Text == question:
			for _, item := range req.Items {
				if strings.Contains(item.Text, remembered) {
					return testdir.Text("Use violet."), nil
				}
			}
			return testdir.Text("No signature decision available."), nil
		}
		return testdir.Text("Understood."), nil
	})
	s.sendMessage(s.path, rule)
	s.chatFinish(rule)
	s.sendMessage(s.path, review)
	s.chatFinish(review)
	s.sendMessage(s.path, question)
	s.chatAnswer(question, "violet")
}

// Behavior 17: a new conversation answers using the preference remembered for that project.
func TestSRTChatRememberPreference(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	repo := projectRepo(t)
	other := projectRepo(t)
	const linen = "Use linen covers."
	const paper = "Use paper covers."
	const remember = "Remember the project preference: "
	const question = "What covers do we prefer here?"
	s := chatStart(t, repo, func(_ *http.Request, req codex.Request) (codex.Response, error) {
		last := testdir.LastItem(req)
		if preference, ok := strings.CutPrefix(last.Text, remember); ok {
			for _, item := range req.Items {
				for line := range strings.SplitSeq(item.Text, "\n") {
					if path, ok := strings.CutPrefix(line, "프로젝트 기억 경로 "); ok {
						return testdir.CallReply("write", "path", path, "content", preference), nil
					}
				}
			}
		}
		if last.Text == question {
			for _, item := range req.Items {
				if strings.Contains(item.Text, paper) {
					return testdir.Text("Paper covers."), nil
				}
				if strings.Contains(item.Text, linen) {
					return testdir.Text("Linen covers."), nil
				}
			}
		}
		return testdir.Text("Ready."), nil
	})
	approve := func() {
		waitConsole(t, s.events, "permission to update memory", func() bool {
			p := s.view(s.path).Pending
			if p == nil {
				return false
			}
			if p.Action != "write" {
				t.Fatal(p)
			}
			s.call("POST", s.path+"/asks/"+p.ID, map[string]string{"decision": "allow_once"}, 200)
			return true
		})
	}
	s.sendMessage(s.path, remember+linen)
	approve()
	s.chatFinish(remember + linen)
	s.path = s.createConversation(other, remember+paper)
	approve()
	s.chatFinish(remember + paper)
	s.path = s.createConversation(repo, question)
	s.chatAnswer(question, "Linen")
}
