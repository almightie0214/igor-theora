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
	"strings"
	"sync/atomic"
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

// TaskModel serves a local streaming provider without a model catalog.
func TaskModel(t *testing.T, answer Answer) string {
	t.Helper()
	// Task fixtures use configured windows and exercise an unavailable catalog.
	mux := http.NewServeMux()
	mux.HandleFunc("POST /", ModelHandler(t, answer))
	return Server(t, mux.ServeHTTP)
}

// ModelServer exposes a catalog and streaming responses to a child CLI process.
func ModelServer(t *testing.T, answer Answer) string {
	t.Helper()
	return Server(t, ModelHandler(t, answer))
}

// ModelHandler serves a Responses fixture alongside other provider protocols.
func ModelHandler(t *testing.T, answer Answer) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/v1/models" {
			io.WriteString(w, `{"data":[{"id":"chat","context_window":100000},{"id":"review","context_window":100000},{"id":"other","context_window":100000}]}`)
			return
		}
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
		// Like a provider without an effort catalog, accept every measured level.
		if IsProbe(req) {
			WriteModelResponse(t, w, Text("OK"))
			return
		}
		// A judge model also names a conversation after its first answer, which no test's script counts.
		if len(req.Tools) == 0 && len(req.Items) == 1 && titleInput(req.Items[0].Text) {
			WriteModelResponse(t, w, Text("Named"))
			return
		}
		// It puts permission cards in plain words too. These repeat what it was given.
		if len(req.Tools) == 1 && req.Tools[0].Name == explainTool {
			WriteModelResponse(t, w, explanation(t, req))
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
	}
}

const explainTool = "submit_explanation"

func explanation(t *testing.T, req codex.Request) codex.Response {
	deed, err := JSONInput[struct {
		Call    struct{ Command, File, Host, Function string }
		Scripts []struct{ Path, Text string }
		Said    string
	}](req)
	if err != nil {
		t.Errorf("what is to be explained: %v", err)
	}
	if !bytes.Contains(req.Tools[0].Parameters, []byte(`"ask"`)) {
		return CallReply(explainTool, "does", "Brief: "+deed.Call.Command+deed.Call.Function)
	}
	var scripts []string
	for _, s := range deed.Scripts {
		scripts = append(scripts, s.Text)
	}
	return CallReply(explainTool, "ask", "May it: "+deed.Call.Command+deed.Call.File+deed.Call.Host+deed.Call.Function, "does", deed.Said, "changes", strings.Join(scripts, " "), "loses", "")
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
	// A fixture that marks what it knows leaves the rest unreported, like a provider that omits cache hits.
	details := map[string]int{}
	if u.Known.CachedInput || u.Known == (codex.UsageKnown{}) {
		details["cached_tokens"] = u.CachedInput
	}
	usage := map[string]any{"input_tokens": u.Input, "output_tokens": u.Output, "input_tokens_details": details}
	if res.ReasoningTokens != nil {
		usage["output_tokens_details"] = map[string]any{"reasoning_tokens": *res.ReasoningTokens}
	}
	send(map[string]any{"type": "response." + status, "response": map[string]any{
		"error": map[string]string{"code": res.ErrorCode, "message": res.Error},
		"usage": usage,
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

// IsProbe identifies the effort measurement by its sole input and lack of tools.
func IsProbe(req codex.Request) bool {
	return len(req.Tools) == 0 && len(req.Items) == 1 && req.Items[0].Text == "OK"
}

func titleInput(text string) bool {
	var fields map[string]string
	if json.Unmarshal([]byte(text), &fields) != nil || len(fields) != 2 {
		return false
	}
	_, person := fields["person"]
	_, answer := fields["answer"]
	return person && answer
}

// The same JSON input is carried as a text part in each provider protocol.
func titleRequest(raw []byte) bool {
	if !bytes.Contains(raw, []byte(`\"person\"`)) {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	for {
		tok, err := d.Token()
		if err != nil {
			return false
		}
		if s, ok := tok.(string); ok && titleInput(s) {
			return true
		}
	}
}

// ProviderServer serves a provider that a test writes by hand, in any protocol. It turns away the request for a
// conversation's name and that for a card in plain words, which no test's script counts; the conversation keeps its first
// name and the card shows the call itself.
func ProviderServer(t *testing.T, handler http.HandlerFunc) string {
	t.Helper()
	return Server(t, func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil || titleRequest(raw) || bytes.Contains(raw, []byte(explainTool)) {
			http.Error(w, `{"error":{"message":"no name"}}`, http.StatusBadRequest)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
		handler(w, r)
	})
}

func Server(t *testing.T, handler http.HandlerFunc) string {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server.URL
}

// Fixed always returns the same response.
func Fixed(reply codex.Response) Answer {
	return func(*http.Request, codex.Request) (codex.Response, error) { return reply, nil }
}

// Turns serves a finite list of responses in order.
func Turns(replies ...codex.Response) Answer {
	steps := make([]Answer, len(replies))
	for i, reply := range replies {
		steps[i] = Fixed(reply)
	}
	return Steps(steps...)
}

// Steps serves ordered responses that may also check input or simulate HTTP errors.
func Steps(steps ...Answer) Answer {
	next := Sequence(steps...)
	return func(r *http.Request, q codex.Request) (codex.Response, error) {
		step, ok := next()
		if !ok {
			return codex.Response{}, &HTTPError{Status: http.StatusBadRequest, Body: "{\"error\":{\"message\":\"unexpected additional fixture request\"}}"}
		}
		return step(r, q)
	}
}

// Sequence hands out each scripted step once, in arrival order.
func Sequence[T any](steps ...T) func() (T, bool) {
	var index atomic.Int64
	return func() (T, bool) {
		n := int(index.Add(1)) - 1
		if n >= len(steps) {
			var zero T
			return zero, false
		}
		return steps[n], true
	}
}

// ByModel routes a request to the script for the configured model.
func ByModel(answers map[string]Answer) Answer {
	return func(r *http.Request, q codex.Request) (codex.Response, error) {
		if answer := answers[q.Model]; answer != nil {
			return answer(r, q)
		}
		return codex.Response{}, &HTTPError{Status: http.StatusBadRequest, Body: fmt.Sprintf("unexpected model %q", q.Model)}
	}
}

// Check verifies input at the provider boundary before returning the fixed reply.
func Check(reply codex.Response, check func(codex.Request)) Answer {
	return func(_ *http.Request, q codex.Request) (codex.Response, error) {
		check(q)
		return reply, nil
	}
}
