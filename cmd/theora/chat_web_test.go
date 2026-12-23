package main_test

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func (s *chatSession) chatReader(provider string) {
	s.t.Helper()
	var settings struct {
		Roles config.Roles `json:"roles"`
	}
	s.get("/api/settings/roles", &settings)
	settings.Roles.Reader = []config.Target{{Provider: provider, Model: "reader", Effort: "low", ContextWindow: 100000}}
	s.call("PUT", "/api/settings/roles", settings, 200)
}

func chatQuote(fact, source string) codex.Response {
	return testdir.CallReply("result", "found", true, "quotes", []map[string]string{{"text": fact, "source": source}})
}

// Behavior 10: web search answers cite the source and explain when the reader does not support search.
func TestSRTChatWebSearch(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	const source = "https://press.example/editions"
	const fact = "The print run was 240."
	const q = "Search for the edition size."
	const retry = "Search for a newer edition."
	search := func(question string) codex.Item {
		return testdir.Call("web_search", "query", "print run", "question", question)
	}
	first, second := search(q), search(retry)
	citation := fact + " (" + source + ")"
	const unsupported = "검색이 없는 provider: anthropic"
	hit := codex.Item{Kind: "web_search_call", Raw: json.RawMessage("{\"type\":\"web_search_call\",\"status\":\"completed\",\"action\":{\"type\":\"search\",\"sources\":[{\"url\":\"https://press.example/editions\"}]}}")}
	readerResult := chatQuote(fact, source)
	readerResult.Items = append([]codex.Item{hit}, readerResult.Items...)
	s := chatStart(t, projectRepo(t), testdir.ByModel(map[string]testdir.Answer{
		"chat": testdir.Steps(testdir.Fixed(testdir.Text("Ready.")), testdir.Fixed(testdir.Reply(first)),
			chatToolReply(t, first.CallID, testdir.Text(citation), fact, source), testdir.Fixed(testdir.Reply(second)),
			chatToolReply(t, second.CallID, testdir.Text(unsupported), "검색", "없는", "anthropic")),
		"reader": testdir.Steps(testdir.Check(readerResult, func(req codex.Request) {
			if !slices.ContainsFunc(req.Tools, func(tool codex.ToolSpec) bool { return tool.Builtin == "web_search" }) || !testdir.ContainsText(req, "print run") {
				t.Errorf("reader did not receive the search tool and query: %+v", req)
			}
		})),
	}))
	s.chatReader("openai")
	s.sendMessage(s.path, q)
	s.chatAnswer(q, fact, source)
	s.chatReader("anthropic")
	s.sendMessage(s.path, retry)
	s.chatAnswer(retry, "검색", "없는", "anthropic")
}

// Behavior 11: reading a URL answers with facts and their source, while a cross-site redirect leaves the material unavailable.
func TestSRTChatReadWebPage(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	const fact = "Doors open at noon."
	mux := http.NewServeMux()
	page := testdir.Server(t, mux.ServeHTTP)
	source := page + "/hours"
	moved := page + "/moved"
	mux.HandleFunc("GET /hours", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, fact) })
	mux.HandleFunc("GET /moved", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, strings.Replace(source, "127.0.0.1", "localhost", 1), http.StatusFound)
	})
	ask := func(url string) string { return "When do the doors open? " + url }
	read := func(url string) codex.Item { return testdir.Call("web_read", "url", url, "question", "Opening time?") }
	first, second := read(source), read(moved)
	fetch, redirect := testdir.Call("fetch", "url", source), testdir.Call("fetch", "url", moved)
	citation := fact + " (" + source + ")"
	const unavailable = "Cross-site redirect: hours unavailable."
	brief := func(url string, tool codex.Item) testdir.Answer {
		return testdir.Check(testdir.Reply(tool), func(req codex.Request) {
			input, err := testdir.JSONInput[struct{ URL string }](req)
			if err != nil || input.URL != url {
				t.Errorf("reader URL = %q, want %q: %v", input.URL, url, err)
			}
		})
	}
	s := chatStart(t, projectRepo(t), testdir.ByModel(map[string]testdir.Answer{
		"chat": testdir.Steps(testdir.Fixed(testdir.Text("Ready.")), testdir.Fixed(testdir.Reply(first)),
			chatToolReply(t, first.CallID, testdir.Text(citation), fact, source), testdir.Fixed(testdir.Reply(second)),
			chatToolReply(t, second.CallID, testdir.Text(unavailable), unavailable)),
		"reader": testdir.Steps(brief(source, fetch), chatToolReply(t, fetch.CallID, chatQuote(fact, source), fact),
			brief(moved, redirect), chatToolReply(t, redirect.CallID, testdir.CallReply("result", "found", false, "items", []string{unavailable}), "다른 사이트")),
	}))
	s.chatReader("openai")
	s.call("POST", "/api/permissions", map[string]string{"action": "web", "target": "127.0.0.1", "effect": "allow"}, 200)
	s.sendMessage(s.path, ask(source))
	s.chatAnswer(ask(source), fact, source)
	// The agent graph names the reader's model and points at the call it served.
	var g agentGraph
	s.get(s.path+"/agents", &g)
	i := slices.IndexFunc(g.Roles, func(r store.RoleModel) bool { return r.Role == "reader" })
	if i < 0 || g.Roles[i].Model != "reader" || g.Roles[i].Calls != 2 || g.Roles[i].Call == nil {
		t.Fatalf("reader in the agent graph: %+v", g.Roles)
	}
	if !slices.ContainsFunc(s.view(s.path).Items, func(it conversation.Item) bool {
		return it.Kind == "tools" && it.ID == *g.Roles[i].Call && it.Calls[0].Name == "web_read" && it.Calls[0].Model == "reader" && slices.Equal(it.Calls[0].Pages, []string{source})
	}) {
		t.Fatalf("reader call %d is not the web_read row", *g.Roles[i].Call)
	}
	s.sendMessage(s.path, ask(moved))
	s.chatAnswer(ask(moved), "redirect", "unavailable")
}
