package studio

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

// codexHTTPTransport is an inactive adapter seam. Only Studio dispatch may give
// it an authorized immutable body; it never refreshes or retries a model call.
type codexHTTPTransport struct {
	client   *http.Client
	endpoint string
	idle     time.Duration
}

func newCodexHTTPTransport() *codexHTTPTransport {
	transport := &http.Transport{
		Proxy:                  nil,
		DialContext:            (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
		TLSHandshakeTimeout:    10 * time.Second,
		ResponseHeaderTimeout:  15 * time.Second,
		MaxResponseHeaderBytes: 32 << 10,
		DisableKeepAlives:      true,
	}
	return &codexHTTPTransport{
		endpoint: CodexProfile().Endpoint, idle: 30 * time.Second,
		client: &http.Client{Transport: transport,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
}

func (t *codexHTTPTransport) execute(ctx context.Context, r InvocationRequest, body []byte, access, workspace string, sink RunLogPublicSink) (out CodexDecodedInvocation, status int, err error) {
	if access == "" || workspace == "" || strings.ContainsAny(access+workspace, "\r\n") {
		return out, 0, ErrUnavailable
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, t.endpoint, bytes.NewReader(body))
	if err != nil {
		return out, 0, ErrUnavailable
	}
	for k, v := range CodexProfile().Headers {
		request.Header.Set(k, v)
	}
	request.Header.Set("Authorization", "Bearer "+access)
	request.Header.Set("ChatGPT-Account-ID", workspace)
	request.Header.Set("session-id", r.Session)
	// A non-replayable POST on a fresh connection has no net/http retry path.
	request.GetBody = nil
	response, err := t.client.Do(request)
	request.Header.Del("Authorization")
	request.Header.Del("ChatGPT-Account-ID")
	if err != nil {
		out.StreamFailure = codexStreamFailure("response_headers", -1, nil, err)
		return out, 0, errors.New("Codex HTTP transport failed; remote effect unknown")
	}
	defer response.Body.Close()
	status = response.StatusCode
	quota := decodeCodexQuotaHeaders(response.Header, time.Now().UTC())
	defer func() { out.Quota = quota }()
	if status != http.StatusOK {
		out.HTTPError = readCodexHTTPError(ctx, response.Body)
		return out, status, errors.New("Codex HTTP status did not prove remote completion")
	}
	if sink == nil {
		out, err = readCodexStream(ctx, cancel, response.Body, r, t.idle, nil)
		return
	}
	batcher := newRunLogBatcher(sink)
	out, err = readCodexStream(ctx, cancel, response.Body, r, t.idle, batcher.Add)
	_ = batcher.Close()
	return
}

// readCodexStream owns a single reader and joins its watchdog before returning.
// Activity only resets the I/O idle deadline, never Flow's progress lease.
func readCodexStream(ctx context.Context, cancel context.CancelFunc, body io.ReadCloser, r InvocationRequest, idle time.Duration, sink RunLogPublicSink) (CodexDecodedInvocation, error) {
	var parser CodexSSEParser
	if err := parser.Start(r, sink); err != nil {
		_ = body.Close()
		return parser.diagnose(CodexDecodedInvocation{}, "request_validation", err, false)
	}
	activity := make(chan struct{}, 1)
	done, joined := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(joined)
		timer := time.NewTimer(idle)
		defer timer.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				_ = body.Close()
				return
			case <-timer.C:
				cancel()
				_ = body.Close()
				return
			case <-activity:
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				timer.Reset(idle)
			}
		}
	}()
	defer func() { close(done); <-joined }()
	buffer := make([]byte, 32<<10)
	for {
		n, err := body.Read(buffer)
		if n > 0 {
			if e := parser.Feed(buffer[:n]); e != nil {
				return codexFeedFailure(body, &parser, e, err == io.EOF)
			}
			select {
			case activity <- struct{}{}:
			default:
			}
		}
		if err == io.EOF {
			return parser.Finish()
		}
		if err != nil {
			if ctx.Err() != nil {
				err = ctx.Err()
			}
			out, _ := parser.diagnose(CodexDecodedInvocation{}, "transport_read", err, false)
			return out, errors.New("Codex stream interrupted; remote effect unknown")
		}
	}
}

func codexFeedFailure(body io.Closer, parser *CodexSSEParser, err error, eof bool) (CodexDecodedInvocation, error) {
	_ = body.Close()
	out, _ := parser.diagnose(CodexDecodedInvocation{}, "decode", err, eof)
	if parser.failure != nil && parser.failure.Phase == "public_observation" {
		return out, errors.New("Codex stream interrupted; remote effect unknown")
	}
	return out, err
}
