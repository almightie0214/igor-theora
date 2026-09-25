package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCodexHTTPErrorDiagnosticRedaction(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		fmt.Fprint(w, `{"error":{"type":"invalid_request_error","code":"invalid_value","param":"tools[0].name","message":"Invalid name; secret-token user@example.invalid"}}`)
	}))
	defer server.Close()
	transport := newCodexHTTPTransport()
	transport.endpoint = server.URL
	r := codecRequest()
	w, err := EncodeCodexInvocation(r, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	out, status, err := transport.execute(context.Background(), r, w.Body, "secret-token", "private-identity", nil)
	if err == nil || status != 400 {
		t.Fatal("non-200 accepted", status, err)
	}
	raw, _ := json.Marshal(out)
	text := string(raw)
	if !strings.Contains(text, `"Type":"invalid_request_error"`) || !strings.Contains(text, `"Param":"tools[0].name"`) || !strings.Contains(text, `"BodyComplete":true`) {
		t.Fatal("missing safe diagnostic", text)
	}
	for _, secret := range []string{"secret-token", "private-identity", "user@example.invalid"} {
		if strings.Contains(text, secret) {
			t.Fatal("diagnostic leaked secret")
		}
	}
	if out.Result.Terminal.Effect != "" || len(out.Events) != 0 {
		t.Fatal("error became provider terminal")
	}
}

func TestCodexHTTPErrorBoundAndCancellation(t *testing.T) {
	raw := strings.Repeat("sensitive ", maxCodexErrorBytes)
	o := readCodexHTTPError(context.Background(), io.NopCloser(strings.NewReader(raw)))
	if o.BodyComplete || o.ReadState != "truncated" || o.PrefixBytes != maxCodexErrorBytes || o.PrefixSHA256 != sha256.Sum256([]byte(raw[:maxCodexErrorBytes])) {
		t.Fatal("body bound", o)
	}
	reader, writer := io.Pipe()
	defer writer.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan *CodexHTTPError, 1)
	go func() { done <- readCodexHTTPError(ctx, reader) }()
	cancel()
	select {
	case result := <-done:
		if result.BodyComplete || result.ReadState != "read_failed" {
			t.Fatal("cancel became complete")
		}
	case <-time.After(time.Second):
		t.Fatal("diagnostic reader not joined")
	}
}

func TestCodexHTTPErrorUntrustedFieldsAreOmitted(t *testing.T) {
	body := `{"error":{"type":"secret-type","code":"private-identity","param":"user@example.invalid","message":"Bearer secret"}}`
	o := readCodexHTTPError(context.Background(), io.NopCloser(strings.NewReader(body)))
	if !o.BodyComplete || o.Type != "" || o.Code != "" || o.Param != "" {
		t.Fatal("untrusted strings persisted")
	}
	raw, _ := json.Marshal(o)
	if strings.Contains(string(raw), "secret") || strings.Contains(string(raw), "private") {
		t.Fatal("secret echoed")
	}
}
