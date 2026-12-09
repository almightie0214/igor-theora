package main_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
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

func chatCite(output string) codex.Response {
	_, data, _ := strings.Cut(output, "\n")
	var result struct {
		Quotes []struct{ Text, Source string }
		Items  []string
	}
	if json.Unmarshal([]byte(data), &result) == nil {
		if len(result.Quotes) > 0 {
			return testdir.Text(result.Quotes[0].Text + " (" + result.Quotes[0].Source + ")")
		}
		return testdir.Text(strings.Join(result.Items, " "))
	}
	return testdir.Text(output)
}

// Behavior 10: web search answers cite the source and explain when the reader does not support search.
func TestSRTChatWebSearch(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	const source = "https://press.example/editions"
	const fact = "The print run was 240."
	const q = "Search for the edition size."
	const retry = "Search for a newer edition."
	s := chatStart(t, projectRepo(t), func(_ *http.Request, req codex.Request) (codex.Response, error) {
		last := testdir.LastItem(req)
		if req.Model == "reader" {
			if !slices.ContainsFunc(req.Tools, func(tool codex.ToolSpec) bool { return tool.Builtin == "web_search" }) || !strings.Contains(last.Text, "print run") {
				return testdir.CallReply("result", "found", false), nil
			}
			hit := codex.Item{Kind: "web_search_call", Raw: json.RawMessage(`{"type":"web_search_call","status":"completed","action":{"type":"search","sources":[{"url":"https://press.example/editions"}]}}`)}
			return testdir.Reply(hit, testdir.Call("result", "found", true, "quotes", []map[string]string{{"text": fact, "source": source}})), nil
		}
		switch {
		case last.Text == q || last.Text == retry:
			return testdir.CallReply("web_search", "query", "print run", "question", last.Text), nil
		case last.Kind == "function_call_output":
			return chatCite(last.Output), nil
		default:
			return testdir.Text("Ready."), nil
		}
	})
	s.chatReader("codex")
	s.sendMessage(s.path, q)
	s.chatAnswer(q, fact, source)
	s.chatReader("claude")
	s.sendMessage(s.path, retry)
	s.chatAnswer(retry, "검색", "없는", "claude")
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
	s := chatStart(t, projectRepo(t), func(_ *http.Request, req codex.Request) (codex.Response, error) {
		last := testdir.LastItem(req)
		if req.Model == "reader" {
			if last.Kind == "function_call_output" {
				if strings.Contains(last.Output, "다른 사이트") {
					return testdir.CallReply("result", "found", false, "items", []string{"Cross-site redirect: hours unavailable."}), nil
				}
				if strings.Contains(last.Output, fact) {
					return chatQuote(fact, source), nil
				}
				return testdir.CallReply("result", "found", false), nil
			}
			var brief struct{ URL string }
			if err := json.Unmarshal([]byte(last.Text), &brief); err != nil {
				return codex.Response{}, fmt.Errorf("reader brief: %w", err)
			}
			return testdir.CallReply("fetch", "url", brief.URL), nil
		}
		switch last.Text {
		case ask(source), ask(moved):
			return testdir.CallReply("web_read", "url", strings.TrimPrefix(last.Text, "When do the doors open? "), "question", "Opening time?"), nil
		}
		if last.Kind == "function_call_output" {
			return chatCite(last.Output), nil
		}
		return testdir.Text("Ready."), nil
	})
	s.chatReader("codex")
	s.call("POST", "/api/permissions", map[string]string{"action": "web", "target": "127.0.0.1", "effect": "allow"}, 200)
	s.sendMessage(s.path, ask(source))
	s.chatAnswer(ask(source), fact, source)
	s.sendMessage(s.path, ask(moved))
	s.chatAnswer(ask(moved), "redirect", "unavailable")
}
