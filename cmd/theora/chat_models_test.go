package main_test

import (
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

const chatModelsPath = "/api/conversations/models"

type chatChoices struct {
	Models []struct {
		Provider, Model string
		Efforts         []string
		Shown           bool
	}
	Problems map[string]string
}

func (c *testConsole) waitChatModels(events <-chan consoleEvent, description string, ready func(chatChoices) bool) {
	c.t.Helper()
	for {
		if receive(c.t, events, nil, description).Kind == "settings" {
			var choices chatChoices
			c.get(chatModelsPath, &choices)
			if ready(choices) {
				return
			}
		}
	}
}

func TestChatModelsDiscoverCatalog(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	writeSettings(t, home, allRoles(modelTarget("codex", "chat")))
	login := func(token string) {
		auth := accountOAuth("codex")
		auth["access_token"] = token
		testdir.WriteJSON(t, filepath.Join(profile, ".theora", "secrets", "codex-auth.json"), auth)
	}
	login("first")
	var queries atomic.Int32
	var offline atomic.Bool
	server := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/backend-api/codex/models" {
			http.NotFound(w, r)
			return
		}
		attempt := queries.Add(1)
		if offline.Load() {
			http.Error(w, fmt.Sprintf("catalog offline (%d)", attempt), 503)
			return
		}
		io.WriteString(w, `{"models":[{"slug":"chat","supported_reasoning_levels":[{"effort":"low"}]}]}`)
	})
	c := startConsole(t, home, profile, server)
	events := c.events(t.Context(), "")
	discovered := func(choices chatChoices) bool {
		return len(choices.Models) == 1 && choices.Models[0].Provider == "codex" && choices.Models[0].Model == "chat" &&
			slices.Equal(choices.Models[0].Efforts, []string{"low"}) && len(choices.Problems) == 0
	}
	c.call("GET", chatModelsPath, nil, 200)
	c.waitChatModels(events, "discovered codex catalog", discovered)
	c.call("DELETE", "/api/accounts/codex", nil, 200)
	c.waitChatModels(events, "logout", func(choices chatChoices) bool { return len(choices.Models) == 0 && len(choices.Problems) == 0 })
	login("first")
	offline.Store(true)
	waitFailure := func(attempt int32) {
		t.Helper()
		reason := fmt.Sprintf("catalog offline (%d)", attempt)
		c.call("GET", chatModelsPath, nil, 200)
		c.waitChatModels(events, reason, func(choices chatChoices) bool { return strings.Contains(choices.Problems["codex"], reason) })
		for range 3 {
			var choices chatChoices
			c.get(chatModelsPath, &choices)
			if !strings.Contains(choices.Problems["codex"], reason) || queries.Load() != attempt {
				t.Fatalf("catalog read retried or lost failure: %d requests, %+v", queries.Load(), choices)
			}
		}
	}
	waitFailure(2)
	login("replacement")
	waitFailure(3)
	c.stop()
	c = startConsole(t, home, profile, server)
	events = c.events(t.Context(), "")
	waitFailure(4)
	offline.Store(false)
	c.call("POST", "/api/models/refresh", map[string]string{"provider": "codex"}, 200)
	c.waitChatModels(events, "recovered codex catalog", discovered)
}

func TestChatModelsSelection(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	writeSettings(t, home, allRoles(modelTarget("codex", "chat")))
	testdir.WriteJSON(t, filepath.Join(profile, ".theora", "secrets", "codex-auth.json"), accountOAuth("codex"))
	server := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/backend-api/codex/models" {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, `{"models":[{"slug":"chat","supported_reasoning_levels":[{"effort":"low"}]},{"slug":"planner","supported_reasoning_levels":[{"effort":"low"}]},{"slug":"extra","context_window":100000,"supported_reasoning_levels":[{"effort":"low"}]}]}`)
	})
	c := startConsole(t, home, profile, server)
	c.call("POST", "/api/models/refresh", map[string]string{"provider": "codex"}, 200)
	check := func(want ...string) {
		t.Helper()
		var choices chatChoices
		c.get(chatModelsPath, &choices)
		var shown []string
		for _, m := range choices.Models {
			if m.Shown {
				shown = append(shown, m.Model)
			}
		}
		if len(choices.Models) != 3 || !slices.Equal(shown, want) {
			t.Fatalf("choices: %+v, want shown %v", choices, want)
		}
	}
	save := func(model string, shown bool, status int) {
		t.Helper()
		c.call("PUT", "/api/settings/chat-models", map[string]any{"provider": "codex", "model": model, "shown": shown}, status)
	}
	check("chat", "planner")
	save("planner", false, 200)
	save("chat", false, 200)
	check("chat")
	c.stop()
	c = startConsole(t, home, profile, server)
	check("chat")
	save("extra", true, 200)
	save("missing", true, 400)
	check("chat", "extra")
	c.stop()
	c = startConsole(t, home, profile, server)
	check("chat", "extra")
}

func TestChatModelsSaveDuringDiscovery(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	roles := allRoles(modelTarget("codex", "chat"))
	roles.Reader = []config.Target{modelTarget("claude", "reader")}
	writeSettings(t, home, roles)
	testdir.WriteJSON(t, filepath.Join(profile, ".theora", "secrets", "codex-auth.json"), accountOAuth("codex"))
	started, release := make(chan struct{}, 1), make(chan struct{})
	finish := sync.OnceFunc(func() { close(release) })
	defer finish()
	var queries atomic.Int32
	var drop atomic.Bool
	server := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/backend-api/codex/models":
			io.WriteString(w, `{"models":[{"slug":"chat","supported_reasoning_levels":[{"effort":"low"}]}]}`)
		case "/v1/models":
			if queries.Add(1) == 1 {
				started <- struct{}{}
			}
			<-release
			if drop.Load() {
				io.WriteString(w, `{"data":[]}`)
			} else {
				io.WriteString(w, `{"data":[{"id":"reader","capabilities":{"effort":{"low":{"supported":true}}}}]}`)
			}
		default:
			http.NotFound(w, r)
		}
	})
	c := startConsole(t, home, profile, server)
	c.call("POST", "/api/accounts", map[string]string{"provider": "claude", "key": "fixture"}, 200)
	save := func() {
		c.call("PUT", "/api/settings/chat-models", map[string]any{"provider": "codex", "model": "chat", "shown": true}, 200)
	}
	c.call("POST", "/api/models/refresh", map[string]string{"provider": "codex"}, 200)
	c.call("GET", chatModelsPath, nil, 200)
	receive(t, started, nil, "first Claude catalog")
	c.call("GET", chatModelsPath, nil, 200)
	save()
	events := c.events(t.Context(), "")
	finish()
	readerShown := func(choices chatChoices) bool {
		return len(choices.Models) == 2 && choices.Models[0].Model == "reader" && choices.Models[0].Shown
	}
	c.waitChatModels(events, "selected Claude reader", readerShown)
	if queries.Load() != 1 {
		t.Fatalf("concurrent Claude catalog requests: %d", queries.Load())
	}
	drop.Store(true)
	c.call("POST", "/api/models/refresh", map[string]string{"provider": "claude"}, 200)
	save()
	drop.Store(false)
	c.call("POST", "/api/models/refresh", map[string]string{"provider": "claude"}, 200)
	c.waitChatModels(events, "unselected Claude reader", func(choices chatChoices) bool {
		return len(choices.Models) == 2 && choices.Models[0].Model == "reader" && !choices.Models[0].Shown
	})
}
