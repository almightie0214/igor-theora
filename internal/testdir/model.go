package testdir

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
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

// Error describes a simulated provider rejection.
func (e *HTTPError) Error() string { return fmt.Sprintf("HTTP %d %s", e.Status, e.Body) }

type Answer func(*http.Request, codex.Request) (codex.Response, error)

// Model returns a client connected to a local streaming Responses provider for this test.
func Model(t *testing.T, answer Answer) *http.Client {
	t.Helper()
	client, err := ModelClient(ModelServer(t, answer))
	if err != nil {
		t.Fatal(err)
	}
	return client
}

// ModelServer exposes the same provider to a child CLI process.
func ModelServer(t *testing.T, answer Answer) string {
	t.Helper()
	return Server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		req, err := ReadModelRequest(r)
		if err != nil {
			t.Errorf("model request: %v", err)
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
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
		WriteModelResponse(t, w, res)
	})
}

// ReadModelRequest decodes a Responses request and leaves the raw JSON readable from its body.
func ReadModelRequest(r *http.Request) (codex.Request, error) {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return codex.Request{}, err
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
		return codex.Request{}, err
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
	return req, nil
}

// WriteModelResponse streams a Responses reply, including text, tool calls, provider errors and usage.
func WriteModelResponse(t *testing.T, w http.ResponseWriter, res codex.Response) {
	t.Helper()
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
}

// ModelClient routes provider HTTP to a local fixture, preserving request paths and the original host.
func ModelClient(serverURL string) (*http.Client, error) {
	endpoint, err := url.Parse(serverURL)
	if err != nil {
		return nil, err
	}
	if serverURL != "" && (endpoint.Scheme != "http" || !net.ParseIP(endpoint.Hostname()).IsLoopback() || endpoint.Port() == "") {
		return nil, fmt.Errorf("expected a loopback HTTP fixture address, got %q", serverURL)
	}
	return &http.Client{Transport: localTransport{endpoint}}, nil
}

type localTransport struct{ local *url.URL }

// RoundTrip sends the request to the fixture or rejects it when no provider was configured.
func (tr localTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if tr.local.Host == "" {
		return nil, fmt.Errorf("no fixture configured for %s", r.URL.Host)
	}
	r = r.Clone(r.Context())
	if r.Host == "" {
		r.Host = r.URL.Host
	}
	r.URL.Scheme, r.URL.Host = tr.local.Scheme, tr.local.Host
	return http.DefaultTransport.RoundTrip(r)
}

func Server(t *testing.T, handler http.HandlerFunc) string {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server.URL
}
