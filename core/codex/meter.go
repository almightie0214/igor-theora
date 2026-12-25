package codex

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"

	"github.com/almightie0214/igor-theora/core/lang"
)

type Attempt func(Destination) (func(*Response) error, error)
type meterKey struct{}
type meterContext struct {
	begin Attempt
	stop  error
}

func WithMeter(ctx context.Context, stop error, begin Attempt) context.Context {
	return context.WithValue(ctx, meterKey{}, meterContext{begin, stop})
}

func BeginAttempt(ctx context.Context, d Destination) (func(*Response) error, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if m, ok := ctx.Value(meterKey{}).(meterContext); ok {
		return m.begin(d)
	}
	return func(*Response) error { return nil }, nil
}

var responseName = regexp.MustCompile(`^resp_[a-zA-Z0-9_-]+$`)

// Only the original account and its fixed Responses endpoint may be queried.
func (c *Client) LookupUsage(ctx context.Context, id string) (Usage, bool, error) {
	if c.opts.URL != "https://api.openai.com/v1/responses" || !responseName.MatchString(id) {
		return Usage{}, false, nil
	}
	req, err := http.NewRequestWithContext(ctx, "GET", c.opts.URL+"/"+id, nil)
	if err != nil {
		return Usage{}, false, err
	}
	sent := c.auth.credentials()
	resp, err := c.authorized(ctx, req, &sent)
	if err != nil {
		return Usage{}, false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 404 || resp.StatusCode == 410 {
		return Usage{}, false, nil
	}
	var raw json.RawMessage
	var meta struct{ ID, Status string }
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&raw) != nil || json.Unmarshal(raw, &meta) != nil || meta.ID != id || meta.Status == "in_progress" || meta.Status == "queued" {
		return Usage{}, false, lang.Errorf("제공자 사용량 조회 대기 중")
	}
	var result Response
	_, err = applyEvent(&result, "response.completed", `{"response":`+string(raw)+"}", nil)
	return result.Usage, true, err
}

// Preserve an in-flight response when only the Task budget cancels the run.
func responseContext(ctx context.Context) (context.Context, func()) {
	m, ok := ctx.Value(meterKey{}).(meterContext)
	if !ok {
		return ctx, func() {}
	}
	child, cancel := context.WithCancel(context.WithoutCancel(ctx))
	stop := context.AfterFunc(ctx, func() {
		if !errors.Is(context.Cause(ctx), m.stop) {
			cancel()
		}
	})
	return child, func() { stop(); cancel() }
}
