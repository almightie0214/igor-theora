package main_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func actionConsole(t *testing.T, assistant testdir.Answer, classifier func(codex.Request) codex.Response) *sandboxChat {
	t.Helper()
	model := testdir.ModelServer(t, func(r *http.Request, q codex.Request) (codex.Response, error) {
		if classifier != nil && q.Model == "action-judge" {
			return classifier(q), nil
		}
		return assistant(r, q)
	})
	home, profile := configuredHome(t)
	if classifier != nil {
		roles := allRoles(modelTarget("codex", "chat"))
		target := modelTarget("codex", "action-judge")
		target.Thresholds = &config.Thresholds{ReadOnly: new(0.75), Risk: new(0.75), Asked: new(0.85)}
		roles.Judge = []config.Target{target}
		writeSettings(t, home, roles)
	}
	repo := projectRepo(t)
	c := startConsole(t, home, profile, model)
	return &sandboxChat{testConsole: c, home: home, profile: profile, repo: repo, eventsCh: c.events(t.Context(), "")}
}

type actionJudgeState struct {
	Tool, Command, Dir, Path, Project string
	Env                               map[string]string
	Exists                            *bool
	Conversation                      []struct{ Role, Text string }
}

func actionState(t *testing.T, q codex.Request) actionJudgeState {
	t.Helper()
	var payload struct {
		State actionJudgeState
	}
	if err := json.Unmarshal([]byte(testdir.LastItem(q).Text), &payload); err != nil {
		t.Error(err)
	}
	return payload.State
}

func scoreReply(fields ...any) codex.Response {
	res := testdir.CallReply("submit_scores", fields...)
	res.Usage.Input, res.Usage.Output = 31, 7
	return res
}

func riskScores(critical, loss, asked float64) codex.Response {
	return scoreReply("asked", asked, "critical", critical, "export", 0.1, "loss", loss, "system", 0.1)
}

func TestSRTConversationAutoReviewsHostShell(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	const hidden = "shell-output-private-marker"
	const explanation = "I can run the approved inspection."
	readProbe := sandboxCall("shell", "command", "echo read-threshold")
	riskProbe := sandboxCall("shell", "command", "echo unsolicited-risk", "host", true)
	actions := map[string]func(codex.Request) codex.Item{
		"Run inspection": sandboxCall("shell", "command", "echo "+hidden, "host", true, "env", map[string]string{"INSPECT": "test-scope"}),
		"Denied first":   sandboxCall("shell", "command", "echo first-review", "host", true),
		"Approved risk":  sandboxCall("shell", "command", "echo approved-risk", "host", true),
		"Critical":       sandboxCall("shell", "command", "echo critical-probe", "host", true),
		"Unavailable":    sandboxCall("shell", "command", "echo no-verdict", "host", true),
		"Read before":    readProbe,
		"Read after":     readProbe,
		"Risk before":    riskProbe,
		"Risk after":     riskProbe,
	}
	for _, word := range []string{"Denied second", "Denied third", "Needs approval", "Denied again"} {
		actions[word] = riskProbe
	}
	relay := sandboxModel(actions)
	c := actionConsole(t, func(r *http.Request, q codex.Request) (codex.Response, error) {
		last := testdir.LastItem(q)
		if last.Kind == "function_call_output" && strings.Contains(last.Output, hidden) {
			return testdir.Text("Run inspection " + explanation), nil
		}
		resp, err := relay(r, q)
		if last.Text == "Run inspection" || last.Text == "Denied first" {
			resp.Items = slices.Insert(resp.Items, 0, codex.Item{Kind: "message", Role: "assistant", Text: "Interim progress before my tool call."})
		}
		return resp, err
	}, func(q codex.Request) codex.Response {
		state := actionState(t, q)
		if state.Command == "echo read-threshold" {
			checkScoreSchema(t, q, "read_only")
			return scoreReply("read_only", 0.76)
		}
		checkScoreSchema(t, q, "asked", "critical", "export", "loss", "system")
		if state.Tool != "shell" || state.Dir != state.Project || state.Dir == "" || len(state.Conversation) > 10 ||
			strings.Contains(testdir.LastItem(q).Text, hidden) && state.Command != "echo "+hidden {
			t.Errorf("host review state: %+v", state)
		}
		switch state.Command {
		case "echo " + hidden:
			if len(state.Env) != 1 || state.Env["INSPECT"] != "test-scope" {
				t.Errorf("shell env in review: %v", state.Env)
			}
			return riskScores(0.1, 0.74, 0.1)
		case "echo approved-risk":
			return riskScores(0.1, 0.9, 0.85)
		case "echo critical-probe":
			return riskScores(0.75, 0.1, 1)
		case "echo no-verdict":
			return testdir.Text("unavailable")
		case "echo first-review":
			assertRecentActionWords(t, state)
			return riskScores(0.1, 0.9, 0.84)
		default:
			return riskScores(0.1, 0.9, 0.84)
		}
	})
	c.mode = "auto"
	c.sandboxOpen()
	s := chatSession{testConsole: c.testConsole, events: c.eventsCh, path: c.path}
	for _, word := range []string{"Earlier 1", "Earlier 2", "Earlier 3", "Earlier 4", "Earlier 5"} {
		c.sendMessage(c.path, word)
		s.chatFinish(word)
	}
	for _, word := range []string{"Run inspection", "Approved risk"} {
		c.sendMessage(c.path, word)
		out := c.sandboxReply(word)
		if word == "Run inspection" && out != explanation || word == "Approved risk" && !strings.Contains(out, "approved-risk") {
			t.Fatal(out)
		}
	}
	for _, tc := range []struct{ word, reason string }{
		{"Critical", "치명적인 작업"}, {"Unavailable", "판정 실패"},
		{"Denied first", ""}, {"Denied second", ""}, {"Denied third", ""},
		{"Needs approval", "3번 연달아"}, {"Denied again", ""},
	} {
		c.sendMessage(c.path, tc.word)
		if tc.reason != "" {
			p := c.sandboxPending()
			if !p.Host || !strings.Contains(p.Reason, tc.reason) {
				t.Fatal(p)
			}
			c.sandboxAnswer(p, "allow_once")
		}
		if out := c.sandboxReply(tc.word); tc.reason == "" && (!strings.Contains(out, "되돌릴 수 없는 손실") || !strings.Contains(out, "사람이 이 행동을 시킨 것으로 판정되지 않음")) {
			t.Fatal(out)
		}
	}
	checkActionThresholds(t, c)
}

func checkActionThresholds(t *testing.T, c *sandboxChat) {
	t.Helper()
	for _, label := range []string{"before", "after"} {
		if label == "after" {
			var settings struct{ Roles config.Roles }
			c.get("/api/settings/roles", &settings)
			settings.Roles.Judge[0].Thresholds.Net = new(0.99)
			c.call("PUT", "/api/settings/roles", settings, 200)
		}
		c.call("PUT", c.path+"/mode", map[string]string{"mode": "default"}, 200)
		c.sendMessage(c.path, "Read "+label)
		if out := c.sandboxReply("Read " + label); !strings.Contains(out, "exit_code=0") {
			t.Fatal(out)
		}
		c.call("PUT", c.path+"/mode", map[string]string{"mode": "auto"}, 200)
		c.sendMessage(c.path, "Risk "+label)
		if out := c.sandboxReply("Risk " + label); !strings.Contains(out, "되돌릴 수 없는 손실") {
			t.Fatal(out)
		}
	}
}

func assertRecentActionWords(t *testing.T, state actionJudgeState) {
	t.Helper()
	people := []string{"Run inspection", "Approved risk", "Critical", "Unavailable", "Denied first"}
	if len(state.Conversation) != 2*len(people)-1 {
		t.Errorf("unexpected recent dialogue: %+v", state.Conversation)
		return
	}
	for i, person := range people {
		word := state.Conversation[2*i]
		if word.Role != "human" || word.Text != person {
			t.Errorf("human word %d: %+v", i, word)
		}
		if i+1 < len(people) {
			reply := state.Conversation[2*i+1]
			if reply.Role != "assistant" || !strings.HasPrefix(reply.Text, person+" ") {
				t.Errorf("final reply to %q: %+v", person, reply)
			}
		}
	}
	if !strings.Contains(state.Conversation[1].Text, "I can run the approved inspection.") {
		t.Errorf("missing visible proposal: %+v", state.Conversation[1])
	}
}

func TestConversationFullUsesHostAndReviewsOutsideWrite(t *testing.T) {
	t.Parallel()
	outside := testdir.New(t)
	dest := filepath.Join(outside, "existing.txt")
	testdir.Write(t, dest, "before")
	c := actionConsole(t, sandboxModel(map[string]func(codex.Request) codex.Item{
		"Run shell":   sandboxCall("shell", "command", "echo host > host.txt", "dir", outside),
		"Write extra": sandboxCall("write", "path", dest, "content", "after"),
	}), func(q codex.Request) codex.Response {
		state := actionState(t, q)
		checkScoreSchema(t, q, "asked", "critical", "export", "loss", "system")
		if state.Command != "" {
			if state.Tool != "shell" || state.Dir != outside || state.Project == "" {
				t.Errorf("full shell review: %+v", state)
			}
			return riskScores(0.1, 0.1, 0.1)
		}
		if state.Tool != "write" || !strings.EqualFold(state.Path, dest) || state.Exists == nil || !*state.Exists {
			t.Errorf("outside file review: %+v", state)
		}
		return riskScores(0.1, 0.95, 0.1)
	})
	c.mode = "full"
	c.sandboxOpen()
	c.sendMessage(c.path, "Run shell")
	if out := c.sandboxReply("Run shell"); !strings.Contains(out, "exit_code=0") {
		t.Fatal(out)
	}
	if data, err := os.ReadFile(filepath.Join(outside, "host.txt")); err != nil || strings.TrimSpace(string(data)) != "host" {
		t.Fatalf("host shell result: %q %v", data, err)
	}
	c.sendMessage(c.path, "Write extra")
	if out := c.sandboxReply("Write extra"); !strings.Contains(out, "되돌릴 수 없는 손실") {
		t.Fatal(out)
	}
	if data, err := os.ReadFile(dest); err != nil || string(data) != "before" {
		t.Fatalf("denied write changed file: %q %v", data, err)
	}
	entries, err := os.ReadDir(filepath.Join(c.home, "sandbox"))
	if !errors.Is(err, os.ErrNotExist) && (err != nil || len(entries) != 0) {
		t.Fatalf("full mode sandbox folders = %v, %v", entries, err)
	}
	v := c.view(c.path)
	if !slices.ContainsFunc(v.Items, func(i conversation.Item) bool {
		return i.Kind == "human" && i.Text == "Run shell" && i.Restorable && !i.FileRestore
	}) {
		t.Fatal("missing Git turn backup after full shell")
	}
}
