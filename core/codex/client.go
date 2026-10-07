package codex

import (
	"bytes"
	"context"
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
		resp, secrets, err := c.send(ctx, req.cacheID(), body)
		known = append(known, secrets...)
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
			refreshed = true
			if err := c.auth.refreshIfCurrent(ctx, c, secrets[0]); err != nil {
				return Response{}, err
			}
			continue
		}
		if err == nil && !retryStatus(resp.StatusCode) {
			return c.readResponse(ctx, resp, known)
		}
		delay := time.Duration(2<<retries) * time.Second
		if resp != nil {
			delay = c.retryDelay(resp, req.RunID, delay, known)
			resp.Body.Close()
		}
		if retries == 5 {
			return Response{}, fmt.Errorf("model request retry limit: %w", ErrProviderUnavailable)
		}
		if err := c.opts.Wait(ctx, delay); err != nil {
			return Response{}, err
		}
		retries++
	}
}

func retryStatus(status int) bool {
	return status == 408 || status == 429 || status >= 500
}

func (c *Client) send(ctx context.Context, run string, body []byte) (*http.Response, []string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.opts.URL, bytes.NewReader(body))
	if err != nil {
		return nil, nil, fmt.Errorf("invalid model endpoint")
	}
	access, _, _, secrets := c.auth.credentials()
	for key, value := range c.opts.Headers(run) {
		req.Header.Set(key, value)
	}
	// These transport headers are required regardless of the protocol hook.
	req.Header.Set("Authorization", "Bearer "+access)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	response, err := c.http.Do(req)
	return response, secrets, err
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
		return Response{}, &ErrProviderRejected{Status: resp.StatusCode, Body: message}
	}
	result, err := c.opts.Decode(resp.Body)
	if ctx.Err() != nil {
		return Response{}, ctx.Err()
	}
	result.Error = safeBody([]byte(result.Error), secrets...)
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
