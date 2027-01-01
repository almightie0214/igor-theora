package main_test

import (
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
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

// Behavior 11: reading a URL answers with facts and their source, also of the pages of a PDF, whatever its server calls it, while
// a cross-site redirect leaves the material unavailable. The PDF is asked for once and is gone after the answer.
func TestSRTChatReadWebPage(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	const fact = "Doors open at noon."
	mux := http.NewServeMux()
	page := testdir.Server(t, mux.ServeHTTP)
	source := page + "/hours"
	moved := page + "/moved"
	plan := page + "/plan"
	var sent atomic.Int32
	mux.HandleFunc("GET /plan", func(w http.ResponseWriter, _ *http.Request) {
		sent.Add(1)
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Write(pagedPDF(25, 0))
	})
	mux.HandleFunc("GET /hours", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, fact) })
	mux.HandleFunc("GET /moved", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, strings.Replace(source, "127.0.0.1", "localhost", 1), http.StatusFound)
	})
	ask := func(url string) string { return "When do the doors open? " + url }
	read := func(url string) codex.Item { return testdir.Call("web_read", "url", url, "question", "Opening time?") }
	first, second, third := read(source), read(moved), read(plan)
	fetch, redirect, whole := testdir.Call("fetch", "url", source), testdir.Call("fetch", "url", moved), testdir.Call("fetch", "url", plan)
	rest := testdir.Call("fetch", "url", plan, "start_page", 21)
	citation := fact + " (" + source + ")"
	const planned = "The plan has two gates."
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
			chatToolReply(t, second.CallID, testdir.Text(unavailable), unavailable), testdir.Fixed(testdir.Reply(third)),
			chatToolReply(t, third.CallID, testdir.Text(planned), planned, plan)),
		"reader": testdir.Steps(brief(source, fetch), chatToolReply(t, fetch.CallID, chatQuote(fact, source), fact),
			brief(moved, redirect), chatToolReply(t, redirect.CallID, testdir.CallReply("result", "found", false, "items", []string{unavailable}), "다른 사이트"),
			brief(plan, whole), chatToolReply(t, whole.CallID, testdir.Reply(rest), plan, "전체 25쪽 가운데 1~20쪽"), testdir.Check(chatQuote(planned, plan), func(q codex.Request) {
				if got := givenPages(q); !slices.Equal(got, []string{"plan (1-20).pdf: 1-20 of 20", "plan (21-25).pdf: 21-25 of 5"}) {
					t.Errorf("reader has the pages %q", got)
				}
			})),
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
	s.sendMessage(s.path, ask(plan))
	s.chatAnswer(ask(plan), planned)
	if left, err := filepath.Glob(filepath.Join(s.home, "projects", "*", "conversations", "*", "readers", "*")); err != nil || len(left) > 0 || sent.Load() != 1 {
		t.Fatalf("the PDF was sent %d times and leaves %q: %v", sent.Load(), left, err)
	}
}
