package codex_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/almightie0214/igor-theora/core/claude"
	"github.com/almightie0214/igor-theora/core/codex"
)

func TestResponsesWebSearchReplay(t *testing.T) {
	const search = `{"type":"web_search_call","id":"ws_1","status":"completed","action":{"type":"search","query":"a","sources":[{"type":"url","url":"https://example.org"}]}}`
	const cited = `{"type":"message","id":"msg_1","role":"assistant","content":[{"type":"output_text","text":"답","annotations":[{"type":"url_citation","url":"https://example.org","start_index":0,"end_index":1}]}]}`
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Tools   []struct{ Type, Name string }
			Input   []json.RawMessage
			Include []string
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		hasSearch, hasResult := false, false
		for _, tool := range body.Tools {
			hasSearch = hasSearch || tool.Type == "web_search" && tool.Name == ""
			hasResult = hasResult || tool.Type == "function" && tool.Name == "result"
		}
		if !hasSearch || !hasResult || !slices.Contains(body.Include, "web_search_call.action.sources") {
			t.Error(body.Tools, body.Include)
		}
		if calls.Add(1) == 2 && (len(body.Input) != 2 || string(body.Input[0]) != search || string(body.Input[1]) != cited) {
			t.Error(body.Input)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, item := range []string{search, cited} {
			fmt.Fprintf(w, "data: {\"type\":\"response.output_item.done\",\"item\":%s}\n\n", item)
		}
		fmt.Fprint(w, "data: {\"type\":\"response.completed\"}\n\n")
	}))
	defer srv.Close()
	auth := &codex.Auth{APIKey: "fixture"}
	opts := codex.CodexOptions(auth)
	opts.URL = srv.URL
	client := codex.NewClient(auth, opts, srv.Client())
	req := codex.Request{Tools: []codex.ToolSpec{{Builtin: "web_search"}, {Name: "result", Parameters: json.RawMessage(`{"type":"object"}`)}}}
	for range 2 {
		resp, err := client.Complete(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}
		req.Items = resp.Items
	}
}

func TestUnsupportedSearchBeforeSending(t *testing.T) {
	auth := &codex.Auth{APIKey: "fixture"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("unsupported provider sent a request")
		w.WriteHeader(400)
	}))
	defer srv.Close()
	for name, opts := range map[string]codex.Options{"hive": codex.HiveOptions(), "vertex": codex.VertexOptions(), "claude": claude.Options(auth), "xai": codex.XAIOptions(), "coral": codex.CoralOptions(), "tokenharbor": codex.TokenHarborOptions()} {
		opts.URL = srv.URL
		_, err := codex.NewClient(auth, opts, srv.Client()).Complete(t.Context(), codex.Request{Tools: []codex.ToolSpec{{Builtin: "web_search"}}})
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Fatal(name, err)
		}
	}
}
