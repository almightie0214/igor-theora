package studio

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCodexTransportLimits(t *testing.T) {
	tr := newCodexHTTPTransport()
	native := tr.client.Transport.(*http.Transport)
	if native.Proxy != nil || !native.DisableKeepAlives || native.ResponseHeaderTimeout <= 0 || native.MaxResponseHeaderBytes <= 0 || tr.client.Timeout <= 0 {
		t.Fatal("unbounded or inherited transport")
	}
	for _, body := range []string{
		"data: " + strings.Repeat("x", MaxCodexFrameBytes),
		strings.Repeat("data: [DONE]\n\n", MaxCodexEvents+1),
		strings.Repeat(":"+strings.Repeat("x", 1000)+"\n\n", 4200),
	} {
		ctx, cancel := context.WithCancel(context.Background())
		_, err := readCodexStream(ctx, cancel, io.NopCloser(strings.NewReader(body)), codecRequest(), time.Second, nil)
		cancel()
		if err == nil {
			t.Fatal("unbounded stream accepted")
		}
	}
}

func TestCodexHTTPHeaderAndCallerCancellation(t *testing.T) {
	for _, header := range []bool{true, false} {
		t.Run(map[bool]string{true: "header", false: "cancel"}[header], func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				if !header {
					w.WriteHeader(200)
					w.(http.Flusher).Flush()
				}
				<-r.Context().Done()
			}))
			defer server.Close()
			tr := newCodexHTTPTransport()
			tr.endpoint = server.URL
			tr.client.Transport.(*http.Transport).ResponseHeaderTimeout = 20 * time.Millisecond
			ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
			defer cancel()
			r := codecRequest()
			wire, _ := EncodeCodexInvocation(r, nil, nil)
			if _, _, err := tr.execute(ctx, r, wire.Body, "fixture", "workspace", nil); err == nil {
				t.Fatal("timeout accepted")
			}
		})
	}
}
