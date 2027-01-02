package codex

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"

	"github.com/almightie0214/igor-theora/core/lang"
)

// Decision sends the protocol-specific payload to this account's fixed endpoint.
// Neither a redirect nor a provider's error body may forward or expose the key.
func (c *Client) Decision(ctx context.Context, body []byte) ([]byte, error) {
	ctx, done := responseContext(ctx)
	defer done()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.opts.URL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	sent := c.auth.credentials()
	sent.setHeaders(req.Header)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	client := *c.http
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return nil, lang.Errorf("허락 판단 연결 실패")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, &ErrProviderRejected{Status: resp.StatusCode, Body: lang.Say("키가 거부됨"), AuthRevision: sent.revision()}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	const limit = 2 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(data) > limit {
		return nil, lang.Errorf("허락 판단 응답 읽기 실패")
	}
	return data, nil
}
