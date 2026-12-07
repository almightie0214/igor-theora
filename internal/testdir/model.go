package testdir

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

// HTTPError is a provider answer other than a stream, such as a 429 or a context overflow.
type HTTPError struct {
	Status int
	Body   string
	Header http.Header
}

func (e *HTTPError) Error() string { return fmt.Sprintf("HTTP %d %s", e.Status, e.Body) }

// Model serves model calls in the OpenAI Responses wire format. Every host the returned
// client dials reaches this server, so a codex API-key account in the isolated profile
// talks to it. answer sees the decoded request; r.Body still holds the raw JSON.
func Model(t *testing.T, answer func(r *http.Request, req codex.Request) (codex.Response, error)) *http.Client {
	t.Helper()
	return ModelWithCatalog(t, answer, nil)
}

// ModelWithCatalog is Model whose GET requests, the provider's model list, get
// catalog's JSON body. A nil catalog answers them 404 like Model.
func ModelWithCatalog(t *testing.T, answer func(r *http.Request, req codex.Request) (codex.Response, error), catalog func(r *http.Request) string) *http.Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" && catalog != nil {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, catalog(r))
			return
		}
		if r.Method != "POST" {
			http.NotFound(w, r)
			return
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			return
		}
		var body struct {
			Model, Instructions string
			Input               []codex.Item
			Tools               []struct {
				Type, Name, Description string
				Parameters              json.RawMessage
			}
			Reasoning   struct{ Effort string }
			ServiceTier string `json:"service_tier"`
		}
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Errorf("model request %s: %v", raw, err)
			http.Error(w, err.Error(), 400)
			return
		}
		req := codex.Request{Model: body.Model, Effort: body.Reasoning.Effort, Instructions: body.Instructions, ServiceTier: body.ServiceTier, Items: body.Input}
		for _, tool := range body.Tools {
			if tool.Type != "function" {
				req.Tools = append(req.Tools, codex.ToolSpec{Builtin: tool.Type})
			} else {
				req.Tools = append(req.Tools, codex.ToolSpec{Name: tool.Name, Description: tool.Description, Parameters: tool.Parameters})
			}
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
		res, err := answer(r, req)
		if e, ok := err.(*HTTPError); ok {
			for k, v := range e.Header {
				w.Header()[k] = v
			}
			w.WriteHeader(e.Status)
			io.WriteString(w, e.Body)
			return
		}
		if err != nil {
			// The caller gave up; the client sees a broken connection.
			panic(http.ErrAbortHandler)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		send := func(v any) {
			data, err := json.Marshal(v)
			if err != nil {
				t.Errorf("model response: %v", err)
			}
			fmt.Fprintf(w, "data: %s\n\n", data)
			http.NewResponseController(w).Flush()
		}
		for _, item := range res.Items {
			if item.Kind == "message" && item.Text != "" {
				send(map[string]string{"type": "response.output_text.delta", "delta": item.Text})
			}
			send(map[string]any{"type": "response.output_item.done", "item": item})
		}
		status := res.Status
		if status == "" {
			status = "completed"
		}
		u := res.Usage
		send(map[string]any{"type": "response." + status, "response": map[string]any{
			"error": map[string]string{"code": res.ErrorCode, "message": res.Error},
			"usage": map[string]any{"input_tokens": u.Input, "output_tokens": u.Output, "input_tokens_details": map[string]int{"cached_tokens": u.CachedInput}},
		}})
	}))
	t.Cleanup(server.Close)
	local, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{Transport: localTransport{local}}
}

type localTransport struct{ local *url.URL }

func (tr localTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.URL.Scheme, r.URL.Host = tr.local.Scheme, tr.local.Host
	return http.DefaultTransport.RoundTrip(r)
}
