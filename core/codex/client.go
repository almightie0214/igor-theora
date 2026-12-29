package codex

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
)

type Options struct {
	ModelsURL        string
	URL              string
	Encode           func(Request) ([]byte, error)
	Decode           func(io.Reader, Stream) (Response, error)
	Headers          map[string]string
	Limit            func(http.Header, []byte) error
	Quota            func([]byte) (Quota, error)
	Reject           func(status int, raw []byte, message string) error
	QuotaURL         string
	QuotaFromHeaders func(http.Header, string) (Quota, bool)
	// RouteHeader carries a turn's sticky routing token: the provider issues it
	// on a response and reads it back on the turn's next requests.
	RouteHeader string
}

type Client struct {
	auth    *Auth
	opts    Options
	http    *http.Client
	version string // Request-local version shared by retries.
}

func NewClient(auth *Auth, opts Options, httpClient *http.Client) *Client {
	return &Client{auth: auth, opts: opts, http: httpClient}
}

func (c Client) Complete(ctx context.Context, req Request) (Response, error) {
	body, err := c.opts.Encode(req)
	if err != nil {
		return Response{}, fmt.Errorf("encode model request: %w", err)
	}
	refreshed, err := c.prepareAuth(ctx)
	if err != nil {
		return Response{}, err
	}
	send, done := responseContext(ctx)
	defer done()
	return c.complete(send, req, body, refreshed)
}

// Accumulates quota headers of every 2xx and 429; the final result, success or error, carries that value.
func (c *Client) complete(ctx context.Context, req Request, body []byte, refreshed bool) (Response, error) {
	var known []string
	var seen *Quota
	for retries, first := 0, true; ; first = false {
		if !first && req.Stream != nil {
			req.Stream(StreamEvent{Restart: true})
		}
		finish, err := BeginAttempt(ctx, req.Destination)
		if err != nil {
			return Response{}, err
		}
		resp, sent, err := c.send(ctx, req, body)
		known = append(known, sent.secrets...)
		if ctx.Err() != nil {
			closeResponse(resp)
			return Response{}, errors.Join(ctx.Err(), finish(&Response{}))
		}
		if err == nil && resp.StatusCode == http.StatusUnauthorized && IsSubscription(sent.provider) && !refreshed {
			resp.Body.Close()
			if e := finish(nil); e != nil {
				return Response{}, e
			}
			refreshed, err = c.auth.refreshIfCurrent(ctx, c, sent)
			if err != nil {
				return Response{}, err
			}
			continue
		}
		if _, ok := errors.AsType[*ErrProviderRejected](err); ok {
			closeResponse(resp)
			return Response{}, errors.Join(authRejection(err, sent), finish(nil))
		}
		q := c.headerQuota(resp, err, req.Model)
		if q != nil {
			seen = MergeQuota(seen, *q)
		}
		again, result, done := c.finishSend(ctx, req, resp, err, known, retries, q, finish)
		if !again {
			return finishAttemptMetadata(result, done, sent, seen)
		}
		retries++
	}
}

func finishAttemptMetadata(result Response, err error, sent authValues, seen *Quota) (Response, error) {
	if seen != nil {
		total := *seen
		total.Windows = append([]QuotaWindow(nil), seen.Windows...)
		result.Quota = &total
	}
	if err == nil {
		result.AuthRevision = sent.revision()
	}
	return result, authRejection(err, sent)
}

func (v authValues) revision() string {
	value := v.apiKey
	if IsSubscription(v.provider) {
		value += "\x00" + v.access + "\x00" + v.refresh
	}
	if len(v.serviceAccount) > 0 {
		value += "\x00" + string(v.serviceAccount)
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(value)))
}

func authRejection(err error, sent authValues) error {
	if rejected, ok := errors.AsType[*ErrProviderRejected](err); ok && rejected.AuthRevision == "" {
		rejected.AuthRevision = sent.revision()
	}
	return err
}

func closeResponse(resp *http.Response) {
	if resp != nil && resp.Body != nil {
		resp.Body.Close()
	}
}

func (c *Client) finishSend(ctx context.Context, req Request, resp *http.Response, sendErr error, known []string, retries int, q *Quota, finish func(*Response) error) (bool, Response, error) {
	if err := recordRejection(resp, sendErr, finish); err != nil {
		return false, Response{}, err
	}
	stop := c.quotaLimit(ctx, resp, sendErr, known, q)
	if ctx.Err() != nil {
		closeResponse(resp)
		return false, Response{}, ctx.Err()
	}
	if stop != nil {
		if resp != nil {
			// Record the same 429 headers as the backoff path, then stop.
			c.retryDelay(resp, req.RunID, 0, known)
		}
		closeResponse(resp)
		return false, Response{}, stop
	}
	if sendErr == nil && resp != nil && !retryStatus(resp.StatusCode) {
		return c.readAttempt(ctx, req, resp, known, retries, finish)

	}
	giveUp := fmt.Errorf("model request retry limit: %w", ErrProviderUnavailable)
	if resp != nil {
		giveUp = &ErrRetryStatus{Status: resp.StatusCode}
	}
	if resp != nil && resp.StatusCode == http.StatusTooManyRequests {
		// A persistent 429 has used this account's retry budget. Let the role try its next account.
		giveUp = &ErrQuotaReached{Body: "rate limit retries exhausted"}
	}
	return c.backoff(ctx, req, resp, known, retries, resp != nil, giveUp)
}

// ErrRetryStatus preserves the HTTP cause after transient retries run out.
type ErrRetryStatus struct{ Status int }

func (e *ErrRetryStatus) Error() string {
	return fmt.Sprintf("model request retry limit (HTTP %d): %v", e.Status, ErrProviderUnavailable)
}
func (e *ErrRetryStatus) Unwrap() error { return ErrProviderUnavailable }

const maxRetries = 5

// backoff waits before the next try, or returns giveUp once the retry budget is spent.
func (c *Client) backoff(ctx context.Context, req Request, resp *http.Response, known []string, retries int, busy bool, giveUp error) (bool, Response, error) {
	delay := time.Duration(2<<retries) * time.Second
	if resp != nil {
		delay = c.retryDelay(resp, req.RunID, delay, known)
		closeResponse(resp)
	}
	if retries == maxRetries || req.Once {
		return false, Response{}, giveUp
	}
	if req.Stream != nil {
		req.Stream(StreamEvent{Retry: &Retry{Busy: busy, At: time.Now().UTC().Add(delay), Try: retries + 1, Of: maxRetries}})
	}
	if err := wait(ctx, delay); err != nil {
		return false, Response{}, err
	}
	return true, Response{}, nil
}

func retryStatus(status int) bool {
	return status == 408 || status == 429 || status >= 500
}

func overloadedFailed(result Response, err error) (string, string, bool) {
	if err != nil || result.Status != "failed" {
		return "", "", false
	}
	switch result.ErrorCode {
	case "server_is_overloaded", "server_error":
		return result.ErrorCode, result.Error, true
	default:
		return "", "", false
	}
}

func (c *Client) send(ctx context.Context, model Request, body []byte) (*http.Response, authValues, error) {
	sent := c.auth.credentials()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sent.endpoint(c.opts.URL, model.Model), bytes.NewReader(body))
	if err != nil {
		return nil, authValues{}, lang.Errorf("invalid model endpoint")
	}
	c.setHeaders(req, model.cacheID())
	if c.opts.RouteHeader != "" && model.Route.Token != "" {
		req.Header.Set(c.opts.RouteHeader, model.Route.Token)
	}
	// These transport headers are required regardless of the protocol hook.
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	response, err := c.authorized(ctx, req, &sent)
	return response, sent, err
}

func (c *Client) readResponse(ctx context.Context, resp *http.Response, secrets []string, stream Stream) (Response, error) {
	defer resp.Body.Close()
	secrets = append(secrets, c.auth.secretValues()...)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if ctx.Err() != nil {
			return Response{}, ctx.Err()
		}
		if err != nil {
			return Response{}, fmt.Errorf("read provider rejection: %w", ErrProviderUnavailable)
		}
		return Response{}, c.rejection(resp.StatusCode, body, secrets)
	}
	result, err := c.opts.Decode(resp.Body, stream)
	if ctx.Err() != nil {
		return Response{}, ctx.Err()
	}
	if c.opts.RouteHeader != "" {
		result.Route = resp.Header.Get(c.opts.RouteHeader)
	}
	for key, values := range resp.Header {
		if strings.Contains(strings.ToLower(key), "model") {
			if result.ModelHeaders == nil {
				result.ModelHeaders = make(map[string][]string)
			}
			result.ModelHeaders[key] = append([]string(nil), values...)
		}
	}
	result.Error = safeBody([]byte(result.Error), secrets...)
	if errors.Is(err, ErrStreamBroken) {
		err = fmt.Errorf("%s: %w", scrub(err.Error(), secrets...), ErrStreamBroken)
	}
	return result, err
}

func (c *Client) rejection(status int, body []byte, secrets []string) error {
	message := safeBody(body, secrets...)
	if responseErrorCode(body) == "context_length_exceeded" {
		return fmt.Errorf("%w: %s", ErrContextOverflow, message)
	}
	if c.opts.Reject != nil {
		if err := c.opts.Reject(status, body, message); err != nil {
			return err
		}
	}
	if status == http.StatusBadRequest {
		if strings.Contains(string(body), "model is not supported") {
			return &ErrModelUnsupported{Status: status, Body: message}
		}
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return &ErrProviderRejected{Status: status, Body: message}
	}
	return &ErrRequestRejected{Status: status, Body: message}
}

func (c *Client) retryDelay(resp *http.Response, run string, fallback time.Duration, secrets []string) time.Duration {
	secrets = append(secrets, c.auth.secretValues()...)
	if resp.StatusCode == http.StatusTooManyRequests {
		attrs := []any{"run", run}
		for key, values := range resp.Header {
			lower := strings.ToLower(key)
			if strings.HasPrefix(lower, "x-codex-") && lower != "x-codex-turn-state" || strings.HasPrefix(lower, "x-ratelimit-") || strings.HasPrefix(lower, "anthropic-ratelimit-") {
				attrs = append(attrs, key, scrub(strings.Join(values, ","), secrets...))
			}
		}
		slog.Info("provider rate limit", attrs...)
	}
	value := resp.Header.Get("Retry-After")
	if seconds, err := strconv.ParseInt(value, 10, 32); err == nil && seconds >= 0 {
		return min(time.Duration(seconds)*time.Second, 120*time.Second)
	}
	if date, err := http.ParseTime(value); err == nil {
		return max(0, min(date.Sub(time.Now()), 120*time.Second))
	}
	return fallback
}

func recordRejection(resp *http.Response, sendErr error, finish func(*Response) error) error {
	if sendErr != nil || resp == nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var missing *Response
		if sendErr != nil || resp == nil {
			missing = &Response{}
		}
		if err := finish(missing); err != nil {
			closeResponse(resp)
			return err
		}
	}
	return nil
}

func (c *Client) readAttempt(ctx context.Context, req Request, resp *http.Response, known []string, retries int, finish func(*Response) error) (bool, Response, error) {
	result, err := c.readResponse(ctx, resp, known, req.Stream)
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if e := finish(&result); e != nil {
			return false, result, e
		}
	}
	if errors.Is(err, ErrStreamBroken) {
		if ctx.Err() != nil {
			return false, Response{}, ctx.Err()
		}
		if retries < maxRetries {
			slog.Info("model stream broken; retrying", "run", req.RunID, "try", retries+1, "cause", err.Error())
		}
		// The server's Retry-After on the broken response still sets the delay.
		return c.backoff(ctx, req, resp, known, retries, false, fmt.Errorf("model request retry limit (stream broken): %v: %w", err, ErrProviderUnavailable))
	}
	// Status, items, and usage are discarded so a later observer cannot treat them as auth.
	if code, message, ok := overloadedFailed(result, err); ok {
		return c.backoff(ctx, req, resp, known, retries, true, fmt.Errorf("model request retry limit (%s): %s: %w", code, message, ErrProviderUnavailable))
	}
	return false, result, err
}
