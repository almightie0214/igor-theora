package main_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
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

func chatCall(name string, fields ...any) codex.Response {
	return testdir.TaskReply(testdir.TaskCall(name, fields...))
}

func chatQuote(fact, source string) codex.Response {
	return chatCall("result", "found", true, "quotes", []map[string]string{{"text": fact, "source": source}})
}

func chatCite(output string) codex.Response {
	_, data, _ := strings.Cut(output, "\n")
	var result struct {
		Quotes []struct{ Text, Source string }
		Items  []string
	}
	if json.Unmarshal([]byte(data), &result) == nil {
		if len(result.Quotes) > 0 {
			return chatText(result.Quotes[0].Text + " (" + result.Quotes[0].Source + ")")
		}
		return chatText(strings.Join(result.Items, " "))
	}
	return chatText(output)
}

// Behavior 10: web search answers cite the source and explain when the reader does not support search.
func TestChatWebSearch(t *testing.T) {
	t.Parallel()
	const source = "https://press.example/editions"
	const fact = "The print run was 240."
	const q = "Search for the edition size."
	const retry = "Search for a newer edition."
	s := chatStart(t, chatRepo(t), func(_ *http.Request, req codex.Request) (codex.Response, error) {
		last := chatLast(req)
		if req.Model == "reader" {
			if !slices.ContainsFunc(req.Tools, func(tool codex.ToolSpec) bool { return tool.Builtin == "web_search" }) || !strings.Contains(last.Text, "print run") {
				return chatCall("result", "found", false), nil
			}
			hit := codex.Item{Kind: "web_search_call", Raw: json.RawMessage(`{"type":"web_search_call","status":"completed","action":{"type":"search","sources":[{"url":"https://press.example/editions"}]}}`)}
			return testdir.TaskReply(hit, testdir.TaskCall("result", "found", true, "quotes", []map[string]string{{"text": fact, "source": source}})), nil
		}
		switch {
		case last.Text == q || last.Text == retry:
			return chatCall("web_search", "query", "print run", "question", last.Text), nil
		case last.Kind == "function_call_output":
			return chatCite(last.Output), nil
		default:
			return chatText("Ready."), nil
		}
	})
	s.chatReader("codex")
	s.chatSend(q)
	s.chatAnswer(q, fact, source)
	s.chatReader("claude")
	s.chatSend(retry)
	s.chatAnswer(retry, "검색", "없는", "claude")
}

// Behavior 11: reading a URL answers with facts and their source, while a cross-site redirect leaves the material unavailable.
func TestChatReadWebPage(t *testing.T) {
	t.Parallel()
	const fact = "Doors open at noon."
	mux := http.NewServeMux()
	page := httptest.NewServer(mux)
	t.Cleanup(page.Close)
	source := page.URL + "/hours"
	moved := page.URL + "/moved"
	mux.HandleFunc("GET /hours", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, fact) })
	mux.HandleFunc("GET /moved", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, strings.Replace(source, "127.0.0.1", "localhost", 1), http.StatusFound)
	})
	ask := func(url string) string { return "When do the doors open? " + url }
	s := chatStart(t, chatRepo(t), func(_ *http.Request, req codex.Request) (codex.Response, error) {
		last := chatLast(req)
		if req.Model == "reader" {
			if last.Kind == "function_call_output" {
				if strings.Contains(last.Output, "다른 사이트") {
					return chatCall("result", "found", false, "items", []string{"Cross-site redirect: hours unavailable."}), nil
				}
				if strings.Contains(last.Output, fact) {
					return chatQuote(fact, source), nil
				}
				return chatCall("result", "found", false), nil
			}
			var brief struct{ URL string }
			if err := json.Unmarshal([]byte(last.Text), &brief); err != nil {
				return codex.Response{}, fmt.Errorf("reader brief: %w", err)
			}
			return chatCall("fetch", "url", brief.URL), nil
		}
		switch last.Text {
		case ask(source), ask(moved):
			return chatCall("web_read", "url", strings.TrimPrefix(last.Text, "When do the doors open? "), "question", "Opening time?"), nil
		}
		if last.Kind == "function_call_output" {
			return chatCite(last.Output), nil
		}
		return chatText("Ready."), nil
	})
	s.chatReader("codex")
	s.call("POST", "/api/permissions", map[string]string{"action": "web", "target": "127.0.0.1", "effect": "allow"}, 200)
	s.chatSend(ask(source))
	s.chatAnswer(ask(source), fact, source)
	s.chatSend(ask(moved))
	s.chatAnswer(ask(moved), "redirect", "unavailable")
}
