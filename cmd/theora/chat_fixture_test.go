package main_test

import (
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// linkFolder makes link a folder link to target, a junction on Windows and a symbolic link
// elsewhere, and removes the link when the test ends.
func linkFolder(t *testing.T, link, target string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/d", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
			t.Fatalf("junction: %s: %v", out, err)
		}
	} else if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Remove(link); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Error(err)
		}
	})
}

// configureModel gives the test profile a fixture API key and configures task roles.
func configureModel(t *testing.T, home, profile string) {
	t.Helper()
	writeSettings(t, home, allRoles(modelTarget("openai", "chat")))
	writeOpenAIKey(t, profile, "fixture")
}

func writeOpenAIKey(t *testing.T, profile, key string) {
	t.Helper()
	testdir.WriteJSON(t, filepath.Join(profile, ".theora", "secrets", "openai-auth.json"), map[string]string{"provider": "openai", "api_key": key})
}

// seedProject commits the shared project contract before any test runs, so no
// test's Git variables reach the repository that every test copies.
func seedProject() error {
	return testdir.Seed(filepath.Join(fixtureDir, "seed"), map[string]string{
		"CLAUDE.md":        "Check the project files.",
		"theora.gate.json": `{"checks":[{"run":"echo ready"}]}`,
	})
}

// projectRepo copies the seeded project into a private temporary directory for one test.
func projectRepo(t *testing.T) string {
	t.Helper()
	return projectIn(t, testdir.New(t))
}

func projectIn(t *testing.T, folder string) string {
	t.Helper()
	repo := filepath.Join(folder, "project")
	if err := os.CopyFS(repo, os.DirFS(filepath.Join(fixtureDir, "seed"))); err != nil {
		t.Fatal(err)
	}
	return repo
}

// createConversation opens a conversation with its first message and returns its detail endpoint.
func (c *testConsole) createConversation(repo, text string) string {
	c.t.Helper()
	return c.createConversationWithMode(repo, text, "")
}

func (c *testConsole) createConversationWithMode(repo, text, mode string) string {
	c.t.Helper()
	return c.createWithModel(repo, text, mode, modelTarget("openai", "chat"))
}

func (c *testConsole) createWithModel(repo, text, mode string, target config.Target) string {
	c.t.Helper()
	c.listChatModels()
	return c.createListedConversation(repo, text, mode, target)
}

func (c *testConsole) listChatModels() {
	c.t.Helper()
	c.call("POST", usedModelsPath+"/refresh", nil, 200)
}

func (c *testConsole) createListedConversation(repo, text, mode string, target config.Target) string {
	c.t.Helper()
	var created struct{ ID string }
	word := map[string]any{"project": repo, "text": text, "model": target}
	if mode != "" {
		word["mode"] = mode
	}
	data := c.call("POST", "/api/conversations", word, 200)
	if err := json.Unmarshal(data, &created); err != nil || created.ID == "" {
		c.t.Fatalf("create conversation: %s: %v", data, err)
	}
	return "/api/conversations/" + created.ID
}

func modelTarget(provider, model string) config.Target {
	return config.Target{Provider: provider, Model: model, Effort: "low", ContextWindow: 100000}
}

func writeSettings(t *testing.T, home string, roles config.Roles) {
	t.Helper()
	testdir.WriteJSON(t, filepath.Join(home, "config", "theora.json"), map[string]any{"models": roles})
}

// alone leaves no model that takes a conversation over from the model chat.
func (c *testConsole) alone() {
	c.t.Helper()
	c.call("PUT", "/api/settings/roles", wire{"roles": wire{"orchestrator": []config.Target{modelTarget("openai", "chat")}}}, 200)
}

// allRoles has a model of its own for each work of a Task, and target beside them. It judges too, unless it is an agent.
func allRoles(target config.Target) config.Roles {
	planner, author, review := target, target, target
	planner.Model, author.Model, review.Model = "planner", "author", "review"
	roles := config.Roles{
		Orchestrator: []config.Target{planner}, Implementer: []config.Target{author},
		Reviewer: []config.Target{review, target},
	}
	if p, known := codex.ProviderByID(target.Provider); known && p.Transport() != "cli" {
		roles.Judge = []config.Target{target}
	}
	return roles
}

func configuredHome(t *testing.T) (string, string) {
	t.Helper()
	home, profile := testdir.Home(t)
	configureModel(t, home, profile)
	return home, profile
}

func (c *testConsole) view(path string) conversation.View {
	c.t.Helper()
	var v conversation.View
	c.get(path, &v)
	if v.Status == "error" {
		c.t.Fatal(v.Error)
	}
	return v
}

// waitAttention waits until the conversation list shows the state.
func (c *testConsole) waitAttention(events consoleEvents, path, state string) (at conversation.Attention) {
	c.t.Helper()
	waitConsole(c.t, events, "conversation to "+state, func() bool {
		var rows []conversation.ListEntry
		c.get("/api/conversations", &rows)
		for _, row := range rows {
			if row.ID == filepath.Base(path) {
				at = row.Attention
			}
		}
		return at.State == state
	})
	return at
}

// toolSteps lists the tool calls a conversation shows, in order.
func toolSteps(v conversation.View) []conversation.Step {
	var steps []conversation.Step
	for _, item := range v.Items {
		steps = append(steps, item.Calls...)
	}
	return steps
}

// toolStep opens one tool call.
func (c *testConsole) toolStep(path string, id int64) conversation.StepDetail {
	c.t.Helper()
	var d conversation.StepDetail
	c.get(path+"/steps/"+strconv.FormatInt(id, 10), &d)
	return d
}

// streamText is the reply being written as the console shows it: one paragraph per message, each with the time it began.
func (c *testConsole) streamText(path string) string {
	c.t.Helper()
	var parts []string
	for _, p := range c.view(path).Stream {
		if p.At.IsZero() {
			c.t.Fatalf("stream part without its start time: %q", p.Text)
		}
		parts = append(parts, p.Text)
	}
	return strings.Join(parts, "\n\n")
}

// turnOrder is the conversation as the screen lists it: the agent's words, tool rows and cards.
func (c *testConsole) turnOrder(path string) []string {
	c.t.Helper()
	var order []string
	for _, i := range c.view(path).Items {
		switch i.Kind {
		case "assistant":
			order = append(order, strings.TrimSpace(i.Text))
		case "tools", "permission":
			order = append(order, i.Kind)
		}
	}
	return order
}

// attach uploads files as the message box does, for the next words sent to the conversation at path or, under /api, to a new one.
func (c *testConsole) attach(path string, files ...codex.File) []store.WordFile {
	c.t.Helper()
	kept := make([]store.WordFile, len(files))
	for i, f := range files {
		if err := json.Unmarshal(c.call("POST", path+"/drafts/files?name="+url.QueryEscape(f.Name), f.Data, 200), &kept[i]); err != nil {
			c.t.Fatal(err)
		}
	}
	return kept
}

func (c *testConsole) sendMessage(path, text string) {
	c.t.Helper()
	c.call("POST", path+"/messages", map[string]string{"text": text}, 200)
}

// waitReply waits for an answer to the last words. An earlier one may read the same, also one of the conversation that this one
// began from, and the conversation is shown at rest until its session takes the words.
func (c *testConsole) waitReply(events consoleEvents, path, answer string) {
	c.t.Helper()
	waitConsole(c.t, events, answer, func() bool {
		view := c.view(path)
		if view.Status != "idle" || len(view.Sent) > 0 {
			return false
		}
		for _, item := range slices.Backward(view.Items) {
			if item.Kind == "human" {
				return false
			}
			if item.Kind == "assistant" && item.Text == answer {
				return true
			}
		}
		return false
	})
}
