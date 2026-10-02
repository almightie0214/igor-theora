package studio

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCodexHTTPUsesStableSessionAffinity(t *testing.T) {
	const session = "session-affinity"
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if r.Header.Get("session-id") != session || r.Header.Get("Session_ID") != "" || body["prompt_cache_key"] != session {
			t.Errorf("adapter affinity: header=%q underscore=%q body=%v", r.Header.Get("session-id"), r.Header.Get("Session_ID"), body["prompt_cache_key"])
		}
		_, _ = w.Write([]byte(codecStream()))
	}))
	t.Cleanup(server.Close)
	transport := newCodexHTTPTransport()
	transport.endpoint = server.URL
	t.Cleanup(transport.client.CloseIdleConnections)
	for _, id := range []string{"first-invocation", "second-invocation"} {
		request := codecRequest()
		request.ID, request.Session = id, session
		wire, err := EncodeCodexInvocation(request, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := transport.execute(t.Context(), request, wire.Body, "fixture", "workspace", nil); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 2 {
		t.Fatal("HTTP retry or missing invocation", calls)
	}
}

func TestCodexHTTPBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
		terminal   bool
	}{
		{"terminal", codecStream(), 200, true},
		{"eof", "data: [DONE]\n\n", 200, false},
		{"unauthorized", codecStream(), 401, false},
		{"redirect", codecStream(), 307, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.Header.Get("Authorization") != "Bearer fixture" || r.Header.Get("ChatGPT-Account-ID") != "workspace" {
					t.Error("missing authentication")
				}
				w.Header().Set("Location", "/again")
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			transport := newCodexHTTPTransport()
			transport.endpoint = server.URL
			defer transport.client.CloseIdleConnections()
			request := codecRequest()
			wire, err := EncodeCodexInvocation(request, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			out, status, err := transport.execute(context.Background(), request, wire.Body, "fixture", "workspace", nil)
			if (err == nil) != tc.terminal || status != tc.status || calls != 1 {
				t.Fatalf("status=%d calls=%d err=%v", status, calls, err)
			}
			if tc.terminal && out.Result.Terminal.Effect != "ended" {
				t.Fatalf("terminal: %+v", out.Result.Terminal)
			}
		})
	}
}

func TestCodexHTTPIdleCancelJoin(t *testing.T) {
	stopped := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(stopped)
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer server.Close()
	transport := newCodexHTTPTransport()
	transport.endpoint, transport.idle = server.URL, 20*time.Millisecond
	defer transport.client.CloseIdleConnections()
	r := codecRequest()
	wire, _ := EncodeCodexInvocation(r, nil, nil)
	if _, _, err := transport.execute(context.Background(), r, wire.Body, "fixture", "workspace", nil); err == nil {
		t.Fatal("idle stream accepted")
	}
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("HTTP request not cancelled")
	}
}

func TestCodexHTTPPublishesBeforeEOF(t *testing.T) {
	frames := strings.Split(commentaryCodecStream(), "\n\n")
	finish := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(strings.Join(frames[:8], "\n\n") + "\n\n"))
		w.(http.Flusher).Flush()
		<-finish
		_, _ = w.Write([]byte(strings.Join(frames[8:], "\n\n")))
	}))
	defer server.Close()
	transport := newCodexHTTPTransport()
	transport.endpoint = server.URL
	defer transport.client.CloseIdleConnections()
	r := codecRequest()
	wire, err := EncodeCodexInvocation(r, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	observed := make(chan []RunLogPublicObservation, 4)
	done := make(chan error, 1)
	go func() {
		_, _, err := transport.execute(t.Context(), r, wire.Body, "fixture", "workspace", func(batch []RunLogPublicObservation) error {
			observed <- batch
			return nil
		})
		done <- err
	}()
	var batch []RunLogPublicObservation
	select {
	case batch = <-observed:
	case <-time.After(time.Second):
		close(finish)
		t.Fatal("public output waited for EOF")
	}
	close(finish)
	if len(batch) != 2 || batch[0].Text != "the answer" || batch[1].Kind != "item_complete" {
		t.Fatal("wrong pre-EOF projection", batch)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestCodexHTTPTransportHasNoTotalDeadline(t *testing.T) {
	transport := newCodexHTTPTransport()
	if transport.client.Timeout != 0 {
		t.Fatal("model response has a total request deadline")
	}
	if transport.idle != 30*time.Second {
		t.Fatal("continuous silence watchdog changed")
	}
	network := transport.client.Transport.(*http.Transport)
	if network.DialContext == nil || network.TLSHandshakeTimeout != 10*time.Second || network.ResponseHeaderTimeout != 15*time.Second {
		t.Fatal("connection safety timeouts changed")
	}
}
