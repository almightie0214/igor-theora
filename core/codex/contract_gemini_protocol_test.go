package codex

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

func TestGeminiProtocol(t *testing.T) {
	t.Run("body", checkGeminiBody)
	t.Run("signature history and deleted calls", checkGeminiHistory)
	t.Run("decode", checkGeminiDecode)
	t.Run("unique call identities", checkGeminiCallIDs)
	t.Run("last usage", checkGeminiLastUsage)
	t.Run("failures", checkGeminiFailures)
}

const geminiParallel = `data: {"candidates":[{"content":{"parts":[{"text":"private thought","thought":true},{"text":"Hel","thoughtSignature":"discard-text-signature"},{"functionCall":{"name":"read","args":{"path":"a"}},"thoughtSignature":"opaque+/signature="},{"functionCall":{"name":"write","args":{}}}]}}]}

data: {"candidates":[{"content":{"parts":[{"text":"lo"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":9,"candidatesTokenCount":4,"thoughtsTokenCount":3,"cachedContentTokenCount":2}}

`

func geminiClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	raw, _ := serviceFixture(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			fmt.Fprint(w, `{"access_token":"gemini-token","expires_in":3600}`)
			return
		}
		if r.Header.Get("Authorization") != "Bearer gemini-token" || r.URL.RequestURI() != "/v1/projects/project-one/locations/global/publishers/google/models/gemini-test:streamGenerateContent?alt=sse" {
			t.Error("wrong Gemini target or bearer", r.URL)
		}
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	return NewClient(serviceAuth(t, raw), serviceOptions(server))
}

func geminiWire(t *testing.T, req Request) map[string]any {
	t.Helper()
	var body map[string]any
	client := geminiClient(t, func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		serviceOK(w, r)
	})
	req.Model = "gemini-test"
	if _, err := client.Complete(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	return body
}

func geminiEqualJSON(t *testing.T, got any, want string) {
	t.Helper()
	var expected any
	if err := json.Unmarshal([]byte(want), &expected); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, expected) {
		t.Fatalf("got %#v\nwant %#v", got, expected)
	}
}

func checkGeminiBody(t *testing.T) {
	got := geminiWire(t, Request{Instructions: "rules", Effort: "high", MaxOutputTokens: 123,
		Items: []Item{{Kind: "message", Role: "user", Text: "look", Images: []Image{{Mime: "image/png", Data: []byte{1, 2, 3}}}},
			{Kind: "message", Role: "assistant", Text: "one "}, {Kind: "message", Role: "assistant", Text: "two"},
			{Kind: "message", Role: "user", Text: "next"}},
		Tools:        []ToolSpec{{Name: "read", Description: "read a file", Parameters: json.RawMessage(`{"type":"object"}`)}},
		OutputSchema: json.RawMessage(`{"type":"object","required":["notes"]}`)})
	geminiEqualJSON(t, got, `{
		"systemInstruction":{"parts":[{"text":"rules"}]},
		"contents":[{"role":"user","parts":[{"text":"look"},{"inlineData":{"mimeType":"image/png","data":"AQID"}}]},
		{"role":"model","parts":[{"text":"one two"}]},{"role":"user","parts":[{"text":"next"}]}],
		"tools":[{"functionDeclarations":[{"name":"read","description":"read a file","parametersJsonSchema":{"type":"object"}}]}],
		"toolConfig":{"functionCallingConfig":{"mode":"AUTO"}},
		"generationConfig":{"maxOutputTokens":123,"thinkingConfig":{"thinkingLevel":"HIGH","includeThoughts":true},
		"responseMimeType":"application/json","responseJsonSchema":{"type":"object","required":["notes"]}}}`)
	bare := geminiWire(t, Request{})
	if bare["generationConfig"] != nil || bare["tools"] != nil || bare["toolConfig"] != nil {
		t.Fatal(bare)
	}
	refresh := geminiWire(t, Request{Refresh: true, MaxOutputTokens: 999})
	geminiEqualJSON(t, refresh["generationConfig"], `{"maxOutputTokens":16}`)
	for _, effort := range []string{"minimal", "medium", "xhigh", "unsupported"} {
		body, err := geminiBody(Request{Effort: effort})
		if err != nil || !strings.Contains(string(body), `"thinkingLevel":"`+strings.ToUpper(effort)+`"`) {
			t.Fatal(string(body), err)
		}
	}
	for _, item := range []Item{{Kind: "image"}, {Kind: "message", Role: "system"}} {
		if _, err := geminiBody(Request{Items: []Item{item}}); err == nil {
			t.Fatal("unsupported item accepted")
		}
	}
}

func geminiRoundtrip(t *testing.T, items []Item) []Item {
	t.Helper()
	raw, err := json.Marshal(items)
	if err != nil {
		t.Fatal(err)
	}
	var restored []Item
	if err := json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	return restored
}

func checkGeminiHistory(t *testing.T) {
	client := geminiClient(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, geminiParallel) })
	first, err := client.Complete(t.Context(), Request{Model: "gemini-test"})
	if err != nil || len(first.Items) != 4 {
		t.Fatal(first, err)
	}
	for _, restored := range []bool{false, true} {
		items := first.Items
		if restored {
			items = geminiRoundtrip(t, items)
		}
		items = append(append([]Item(nil), items...),
			Item{Kind: "function_call_output", CallID: items[3].CallID, Output: "B"},
			Item{Kind: "message", Role: "user", Text: "note", Images: []Image{{Mime: "image/png", Data: []byte{1, 2, 3}}}},
			Item{Kind: "function_call_output", CallID: items[2].CallID, Output: "A"})
		body := geminiWire(t, Request{Items: items})
		geminiEqualJSON(t, body["contents"], `[
		{"role":"model","parts":[{"text":"Hello"},{"functionCall":{"name":"read","args":{"path":"a"}},"thoughtSignature":"opaque+/signature="},{"functionCall":{"name":"write","args":{}}}]},
		{"role":"user","parts":[{"functionResponse":{"name":"read","response":{"output":"A"}}},{"functionResponse":{"name":"write","response":{"output":"B"}}},{"text":"note"},{"inlineData":{"mimeType":"image/png","data":"AQID"}}]}]`)
	}
	for _, tc := range []struct {
		name string
		drop map[string]bool
		want string
	}{
		{"all", map[string]bool{first.Items[2].CallID: true, first.Items[3].CallID: true}, `[{"role":"model","parts":[{"text":"Hello"}]}]`},
		{"tail", map[string]bool{first.Items[3].CallID: true}, `[{"role":"model","parts":[{"text":"Hello"},{"functionCall":{"name":"read","args":{"path":"a"}},"thoughtSignature":"opaque+/signature="}]}]`},
		{"signed first", map[string]bool{first.Items[2].CallID: true}, `[{"role":"model","parts":[{"text":"Hello"},{"functionCall":{"name":"write","args":{}},"thoughtSignature":"skip_thought_signature_validator"}]}]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var items []Item
			for _, item := range first.Items {
				if item.Kind != "function_call" || !tc.drop[item.CallID] {
					items = append(items, item)
				}
			}
			geminiEqualJSON(t, geminiWire(t, Request{Items: items})["contents"], tc.want)
		})
	}
	inherited := geminiRoundtrip(t, []Item{{Kind: "function_call", CallID: "claude-call", Name: "read", Arguments: `{}`},
		{Kind: "function_call_output", CallID: "claude-call", Output: "A"}})
	geminiEqualJSON(t, geminiWire(t, Request{Items: inherited})["contents"], `[
	{"role":"model","parts":[{"functionCall":{"name":"read","args":{}},"thoughtSignature":"skip_thought_signature_validator"}]},
	{"role":"user","parts":[{"functionResponse":{"name":"read","response":{"output":"A"}}}]}]`)
	// Unmatched outputs stay in their original position among user parts.
	orphan := []Item{{Kind: "message", Role: "user", Text: "before"}, {Kind: "function_call_output", CallID: "orphan", Name: "read", Output: "out"}, {Kind: "message", Role: "user", Text: "after"}}
	geminiEqualJSON(t, geminiWire(t, Request{Items: orphan})["contents"], `[{"role":"user","parts":[{"text":"before"},{"functionResponse":{"name":"read","response":{"output":"out"}}},{"text":"after"}]}]`)
}

func checkGeminiDecode(t *testing.T) {
	var events []StreamEvent
	client := geminiClient(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, geminiParallel) })
	got, err := client.Complete(t.Context(), Request{Model: "gemini-test", Observer: func(event StreamEvent) error {
		if event.Op == "append" {
			events = append(events, event)
		}
		return nil
	}})
	wantUsage := Usage{Input: 9, Output: 7, CachedInput: 2, Known: UsageKnown{Input: true, Output: true, CachedInput: true}}
	if err != nil || got.Status != "completed" || got.Usage != wantUsage || len(got.Items) != 4 || got.Items[0].Text != "Hello" {
		t.Fatal(got, err)
	}
	if len(events) != 5 {
		t.Fatal(events)
	}
	want := []StreamEvent{{Op: "append", Kind: "summary", Text: "private thought"}, {Op: "append", Kind: "text", Item: 1, Text: "Hel"},
		{Op: "append", Kind: "arguments", Item: 2, Text: `{"path":"a"}`, Name: "read", CallID: got.Items[2].CallID, ItemID: got.Items[2].CallID},
		{Op: "append", Kind: "arguments", Item: 3, Text: `{}`, Name: "write", CallID: got.Items[3].CallID, ItemID: got.Items[3].CallID}, {Op: "append", Kind: "text", Item: 1, Text: "lo"}}
	for i := range events {
		want[i].Target = events[0].Target
	}
	if !reflect.DeepEqual(events, want) {
		t.Fatal(events)
	}
}

func checkGeminiCallIDs(t *testing.T) {
	client := geminiClient(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, geminiParallel) })
	got, err := client.Complete(t.Context(), Request{Model: "gemini-test"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := client.Complete(t.Context(), Request{Model: "gemini-test"})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, item := range append(got.Items, second.Items...) {
		if item.Kind != "function_call" {
			continue
		}
		if !regexp.MustCompile(`^theora-call-[0-9a-f]{16}$`).MatchString(item.CallID) || seen[item.CallID] {
			t.Fatal("call identity collision", item.CallID)
		}
		seen[item.CallID] = true
	}
}

func checkGeminiLastUsage(t *testing.T) {
	// The last reported usage wins, including a frame after the finish reason.
	late := geminiParallel + "data: {\"usageMetadata\":{\"promptTokenCount\":11,\"candidatesTokenCount\":5,\"cachedContentTokenCount\":3}}\n\n"
	last, err := decodeGemini(strings.NewReader(late), nil)
	if err != nil || last.Usage.Input != 11 || last.Usage.Output != 5 || last.Usage.CachedInput != 3 {
		t.Fatal(last, err)
	}
}

func checkGeminiFailures(t *testing.T) {
	for _, tc := range []struct{ frame, status, code string }{
		{`{"candidates":[{"finishReason":"STOP"}]}`, "completed", ""},
		{`{"candidates":[{"finishReason":"MAX_TOKENS"}]}`, "incomplete", ""},
		{`{"candidates":[{"finishReason":"SAFETY"}]}`, "failed", "SAFETY"},
		{`{"promptFeedback":{"blockReason":"PROHIBITED_CONTENT"}}`, "failed", "PROHIBITED_CONTENT"},
		{`{"error":{"code":503,"status":"UNAVAILABLE","message":"busy"}}`, "failed", "UNAVAILABLE"},
		{`{"error":{"code":"content_policy","message":"denied"}}`, "failed", "content_policy"},
	} {
		client := geminiClient(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "data: "+tc.frame+"\n\n") })
		got, err := client.Complete(t.Context(), Request{Model: "gemini-test"})
		if err != nil || got.Status != tc.status || got.ErrorCode != tc.code {
			t.Fatal(got, err)
		}
	}
	for _, stream := range []string{"", "data: {}\n\n"} {
		if _, err := decodeGemini(strings.NewReader(stream), nil); !errors.Is(err, ErrStreamBroken) {
			t.Fatal(err)
		}
	}
	if _, err := decodeGemini(strings.NewReader("data: {\n\n"), nil); !errors.Is(err, ErrProviderUnavailable) {
		t.Fatal(err)
	}
	cause := errors.New("sink failed")
	_, err := decodeGemini(strings.NewReader(geminiParallel), func(StreamEvent) error { return cause })
	var delivery *ErrStreamObserver
	if !errors.As(err, &delivery) || delivery.Cause != cause {
		t.Fatal(err)
	}
	_, err = decodeGemini(io.MultiReader(strings.NewReader(geminiParallel), brokenGeminiReader{}), nil)
	if !errors.Is(err, ErrStreamBroken) {
		t.Fatal(err)
	}
}

type brokenGeminiReader struct{}

func (brokenGeminiReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }
