package codex

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

type Options struct {
	URL, TokenURL string
	Encode        func(Request) ([]byte, error)
	Decode        func(io.Reader) (Response, error)
	Headers       func(run string) map[string]string
	Limit         func(http.Header, []byte) error
	Now           func() time.Time
	Wait          func(context.Context, time.Duration) error
	Logger        *slog.Logger
	IdleTimeout   time.Duration

	CatalogURL       string
	QuotaURL         string
	ModelsURL        string
	QuotaFromHeaders func(http.Header) (Quota, bool)
	NoRefresh        bool
}

type Client struct {
	auth *Auth
	opts Options
	http *http.Client
}

func NewClient(auth *Auth, opts Options) *Client {
	if opts.URL == "" {
		opts.URL = "https://chatgpt.com/backend-api/codex/responses"
	}
	if opts.Encode == nil {
		opts.Encode = requestBody
	}
	if opts.Decode == nil {
		opts.Decode = DecodeStream
	}
	if opts.Headers == nil {
		opts.Headers = CodexOptions(auth).Headers
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Wait == nil {
		opts.Wait = wait
	}
	if opts.Logger == nil {
		opts.Logger = slog.New(slog.NewJSONHandler(os.Stderr, nil))
	}
	if opts.IdleTimeout <= 0 {
		opts.IdleTimeout = 120 * time.Second
	}
	return &Client{auth: auth, opts: opts, http: newHTTPClient(opts.IdleTimeout)}
}

func (c *Client) Complete(ctx context.Context, req Request) (Response, error) {
	if c.auth == nil {
		return Response{}, ErrNotLoggedIn
	}
	body, err := c.opts.Encode(req)
	if err != nil {
		return Response{}, fmt.Errorf("encode model request: %w", err)
	}
	refreshed, err := c.prepareAuth(ctx)
	if err != nil {
		return Response{}, err
	}
	return c.complete(ctx, req, body, refreshed)
}

func (c *Client) complete(ctx context.Context, req Request, body []byte, refreshed bool) (Response, error) {
	var known []string
	for retries := 0; ; {
		resp, sent, err := c.send(ctx, req.cacheID(), body)
		known = append(known, sent.secrets...)
		if ctx.Err() != nil {
			if resp != nil {
				resp.Body.Close()
			}
			return Response{}, ctx.Err()
		}
		if err == nil && resp.StatusCode == http.StatusUnauthorized && !refreshed {
			resp.Body.Close()
			if c.opts.NoRefresh {
				return Response{}, ErrTokenExpired
			}
			refreshed, err = c.auth.refreshIfCurrent(ctx, c, sent)
			if err != nil {
				return Response{}, err
			}
			continue
		}
		again, result, done := c.finishSend(ctx, req, resp, err, known, retries)
		if !again {
			return result, done
		}
		retries++
	}
}

func closeResponse(resp *http.Response) {
	if resp != nil && resp.Body != nil {
		resp.Body.Close()
	}
}

// finishSend applies the 429 limit hook, then the existing backoff.
// A hook error ends the call. The sixth failure is exhausted only when that
// failure is still a 429; 408, 5xx, and connection failures stay unavailable.
func (c *Client) finishSend(ctx context.Context, req Request, resp *http.Response, sendErr error, known []string, retries int) (bool, Response, error) {
	body, stop := c.accountLimit(ctx, resp, sendErr, known)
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
		result, err := c.readResponse(ctx, resp, known)
		if errors.Is(err, ErrStreamBroken) {
			return c.retryBroken(ctx, req, retries, err)
		}
		// An overloaded failed stream shares the 408/5xx loop. Status, items,
		// and usage are discarded so a later observer cannot treat them as auth.
		if code, message, ok := overloadedFailed(result, err); ok {
			return c.retryOverloaded(ctx, req, resp, known, retries, code, message)
		}
		return false, result, err
	}
	delay := time.Duration(2<<retries) * time.Second
	if resp != nil {
		delay = c.retryDelay(resp, req.RunID, delay, known)
		closeResponse(resp)
	}
	if retries == 5 {
		return false, Response{}, retryLimitResult(resp, sendErr, body, limitSecrets(known, c.auth))
	}
	if err := c.opts.Wait(ctx, delay); err != nil {
		return false, Response{}, err
	}
	return true, Response{}, nil
}

func retryStatus(status int) bool {
	return status == 408 || status == 429 || status >= 500
}

// overloadedFailed is an SSE response.failed that is a server outage.
// The caller retries it like a 5xx and does not keep the failed response.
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

func (c *Client) retryOverloaded(ctx context.Context, req Request, resp *http.Response, known []string, retries int, code, message string) (bool, Response, error) {
	delay := time.Duration(2<<retries) * time.Second
	if resp != nil {
		delay = c.retryDelay(resp, req.RunID, delay, known)
		closeResponse(resp)
	}
	if retries == 5 {
		return false, Response{}, fmt.Errorf("model request retry limit (%s): %s: %w", code, message, ErrProviderUnavailable)
	}
	if err := c.opts.Wait(ctx, delay); err != nil {
		return false, Response{}, err
	}
	return true, Response{}, nil
}

func (c *Client) retryBroken(ctx context.Context, req Request, retries int, lastErr error) (bool, Response, error) {
	if ctx.Err() != nil {
		return false, Response{}, ctx.Err()
	}
	if retries == 5 {
		return false, Response{}, fmt.Errorf("model request retry limit (stream broken): %v: %w", lastErr, ErrProviderUnavailable)
	}
	delay := time.Duration(2<<retries) * time.Second
	c.opts.Logger.Info("model stream broken; retrying", "run", req.RunID, "try", retries+1, "delay", delay, "cause", lastErr.Error())
	if err := c.opts.Wait(ctx, delay); err != nil {
		return false, Response{}, err
	}
	return true, Response{}, nil
}

func (c *Client) send(ctx context.Context, run string, body []byte) (*http.Response, authValues, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.opts.URL, bytes.NewReader(body))
	if err != nil {
		return nil, authValues{}, fmt.Errorf("invalid model endpoint")
	}
	sent := c.auth.credentials()
	for key, value := range c.opts.Headers(run) {
		req.Header.Set(key, value)
	}
	// These transport headers are required regardless of the protocol hook.
	req.Header.Set("Authorization", "Bearer "+sent.access)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	response, err := c.http.Do(req)
	return response, sent, err
}

func (c *Client) readResponse(ctx context.Context, resp *http.Response, secrets []string) (Response, error) {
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
		message := safeBody(body, secrets...)
		if c.auth.Provider == "claude" && resp.StatusCode == http.StatusBadRequest && strings.Contains(string(body), "prompt is too long") {
			return Response{}, fmt.Errorf("%w (HTTP 400): %s", ErrContextOverflow, message)
		}
		if resp.StatusCode == http.StatusBadRequest && strings.Contains(string(body), "model is not supported") {
			return Response{}, &ErrModelUnsupported{Status: resp.StatusCode, Body: message}
		}
		return Response{}, &ErrProviderRejected{Status: resp.StatusCode, Body: message}
	}
	result, err := c.opts.Decode(resp.Body)
	if ctx.Err() != nil {
		return Response{}, ctx.Err()
	}
	result.Error = safeBody([]byte(result.Error), secrets...)
	if errors.Is(err, ErrStreamBroken) {
		err = fmt.Errorf("%s: %w", scrub(err.Error(), secrets...), ErrStreamBroken)
	}
	if c.opts.QuotaFromHeaders != nil {
		if q, ok := c.opts.QuotaFromHeaders(resp.Header); ok {
			result.Quota = &q
		}
	}
	return result, err
}

func (c *Client) retryDelay(resp *http.Response, run string, fallback time.Duration, secrets []string) time.Duration {
	secrets = append(secrets, c.auth.secretValues()...)
	if resp.StatusCode == http.StatusTooManyRequests {
		attrs := []any{"run", run}
		for key, values := range resp.Header {
			lower := strings.ToLower(key)
			if strings.HasPrefix(lower, "x-codex-") || strings.HasPrefix(lower, "x-ratelimit-") || strings.HasPrefix(lower, "anthropic-ratelimit-") {
				attrs = append(attrs, key, scrub(strings.Join(values, ","), secrets...))
			}
		}
		c.opts.Logger.Info("provider rate limit", attrs...)
	}
	value := resp.Header.Get("Retry-After")
	if seconds, err := strconv.ParseInt(value, 10, 32); err == nil && seconds >= 0 {
		return min(time.Duration(seconds)*time.Second, 120*time.Second)
	}
	if date, err := http.ParseTime(value); err == nil {
		return max(0, min(date.Sub(c.opts.Now()), 120*time.Second))
	}
	return fallback
}
