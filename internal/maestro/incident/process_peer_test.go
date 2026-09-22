package incident

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestProcessPeerPreservesTimeoutAndCancellation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
	}))
	defer server.Close()
	for _, canceled := range []bool{false, true} {
		t.Run(map[bool]string{false: "timeout", true: "caller_cancel"}[canceled], func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if canceled {
				cancel()
			}
			client := &http.Client{Timeout: 30 * time.Millisecond}
			defer client.CloseIdleConnections()
			peer := processFlowPeer{session: peerSession{Origin: server.URL}, client: client}
			err := peer.call(ctx, "investigation/apply", struct{}{}, &struct{}{})
			want := context.DeadlineExceeded
			if canceled {
				want = context.Canceled
			}
			if !errors.Is(err, want) {
				t.Fatalf("cause = %v, want %v", err, want)
			}
			var callErr *PeerCallError
			if !errors.As(err, &callErr) || callErr.Route != "investigation/apply" || callErr.Stage != "transport" {
				t.Fatalf("missing peer context: %v", err)
			}
			var urlErr *url.Error
			var netErr net.Error
			if !errors.As(err, &urlErr) || !errors.As(err, &netErr) || netErr.Timeout() == canceled {
				t.Fatalf("transport cause lost: %v", err)
			}
		})
	}
}

type peerTestTransport func(*http.Request) (*http.Response, error)

func (f peerTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type peerTestReader struct{ err error }

func (r peerTestReader) Read([]byte) (int, error) { return 0, r.err }

func TestProcessPeerErrorsRetainCauseWithoutLeaking(t *testing.T) {
	privateCause := errors.New("private-bearer response-body http://unsafe.invalid/?secret=token")
	transportCause := &net.OpError{Op: "dial", Net: "tcp", Err: privateCause}
	for _, test := range []struct {
		name, stage string
		status      int
		body        io.Reader
		transport   error
		cause       error
	}{
		{"connection", "transport", 0, nil, transportCause, transportCause},
		{"status", "status", http.StatusServiceUnavailable, strings.NewReader(privateCause.Error()), nil, nil},
		{"read", "read", http.StatusOK, peerTestReader{privateCause}, nil, privateCause},
		{"decode", "decode", http.StatusOK, strings.NewReader(`{"private-bearer":"response-body", broken}`), nil, nil},
		{"oversize", "read", http.StatusOK, strings.NewReader(strings.Repeat("x", (4<<20)+1)), nil, errPeerResponseTooLarge},
	} {
		t.Run(test.name, func(t *testing.T) {
			client := &http.Client{Transport: peerTestTransport(func(*http.Request) (*http.Response, error) {
				if test.transport != nil {
					return nil, test.transport
				}
				return &http.Response{StatusCode: test.status, Body: io.NopCloser(test.body)}, nil
			})}
			peer := processFlowPeer{session: peerSession{Origin: "http://unsafe.invalid/?secret=token", Bearer: "private-bearer"}, client: client}
			err := peer.call(context.Background(), "investigation/query", struct{}{}, &struct{}{})
			var callErr *PeerCallError
			if !errors.As(err, &callErr) || callErr.Route != "investigation/query" || callErr.Stage != test.stage {
				t.Fatalf("peer context = %v", err)
			}
			if test.cause != nil && !errors.Is(err, test.cause) {
				t.Fatalf("cause lost: %v", err)
			}
			if test.stage == "status" && callErr.StatusCode != test.status {
				t.Fatal("HTTP status lost")
			}
			assertPeerDiagnosticSafe(t, err)
			assertPeerErrorType(t, err, test.name)
		})
	}
}

func assertPeerDiagnosticSafe(t *testing.T, err error) {
	t.Helper()
	for _, private := range []string{"private-bearer", "response-body", "unsafe.invalid", "secret=token"} {
		if strings.Contains(err.Error(), private) {
			t.Fatalf("private diagnostic escaped: %v", err)
		}
	}
}

func assertPeerErrorType(t *testing.T, err error, kind string) {
	t.Helper()
	var syntax *json.SyntaxError
	var operation *net.OpError
	if kind == "decode" && !errors.As(err, &syntax) {
		t.Fatal("JSON error type lost")
	}
	if kind == "connection" && !errors.As(err, &operation) {
		t.Fatal("connection error type lost")
	}
}
