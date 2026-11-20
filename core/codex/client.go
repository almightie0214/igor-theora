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
	"os"
	"strconv"
	"strings"
	"time"
)

type Options struct {
	URL, TokenURL string
	Encode        func(Request) ([]byte, error)
	Decode        func(io.Reader, StreamObserver) (Response, error)
	Headers       func(run string) map[string]string
	Limit         func(http.Header, []byte) error
	Quota         func([]byte) (Quota, error)
	Reject        func(status int, raw []byte, message string) error
	Now           func() time.Time
	Wait          func(context.Context, time.Duration) error
	Logger        *slog.Logger
	IdleTimeout   time.Duration

	CatalogURL         string
	QuotaURL           string
	ModelsURL          string
	ListModels         func([]byte) (map[string]CatalogModel, string, error)
	OrganizationHeader string
	QuotaFromHeaders   func(http.Header, string) (Quota, bool)
	NoRefresh          bool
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
		opts.Decode = decodeProgress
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
	req.Observer = c.streamObserver(req)
	return c.complete(ctx, req, body, refreshed)
}

// Accumulates quota headers of every 2xx and 429; the final result, success or error, carries that value.
func (c *Client) complete(ctx context.Context, req Request, body []byte, refreshed bool) (Response, error) {
	var known []string
	var seen *Quota
	for retries := 0; ; {
		resp, sent, err := c.sendAttempt(ctx, req, body)
		known = append(known, sent.secrets...)
		if observerFailed(err) {
			return Response{}, err
		}
		if ctx.Err() != nil {
			closeResponse(resp)
			if delivery := invalidateStream(req, resp); delivery != nil {
				return Response{}, delivery
			}
			return Response{}, ctx.Err()
		}
		if err == nil && resp.StatusCode == http.StatusUnauthorized {
			if sent.key() {
				closeResponse(resp)
				return Response{}, &ErrProviderRejected{Status: 401, Body: sent.provider + " API key rejected", AuthRevision: sent.revision()}
			}
			if !refreshed && !req.Refresh {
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
		}
		var rejected *ErrProviderRejected
		if errors.As(err, &rejected) {
			closeResponse(resp)
			return Response{}, authRejection(err, sent)
		}
		q := c.headerQuota(resp, err, req.Model)
		if q != nil {
			seen = MergeQuota(seen, *q)
		}
		again, result, done := c.finishSend(ctx, req, resp, err, known, retries, q)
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
	if err == nil && result.Status == "failed" {
		var rejected *ErrProviderRejected
		if errors.As(FailedResponseError(result), &rejected) {
			result.AuthRevision = sent.revision()
		}
	}
	return result, authRejection(err, sent)
}

func (v authValues) revision() string {
	value := v.apiKey + "\x00" + v.access + "\x00" + v.refresh
	if len(v.serviceAccount) > 0 {
		value += "\x00" + string(v.serviceAccount)
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(value)))
}

func authRejection(err error, sent authValues) error {
	var rejected *ErrProviderRejected
	if errors.As(err, &rejected) && rejected.AuthRevision == "" {
		rejected.AuthRevision = sent.revision()
	}
	return err
}

func closeResponse(resp *http.Response) {
	if resp != nil && resp.Body != nil {
		resp.Body.Close()
	}
}

func (c *Client) finishSend(ctx context.Context, req Request, resp *http.Response, sendErr error, known []string, retries int, q *Quota) (bool, Response, error) {
	stop := c.quotaLimit(ctx, resp, sendErr, known, q)
	if ctx.Err() != nil {
		closeResponse(resp)
		if delivery := invalidateStream(req, resp); delivery != nil {
			return false, Response{}, delivery
		}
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
	if req.Refresh {
		result, err := c.finishRefresh(ctx, req, resp, sendErr, known)
		return false, result, err
	}
	if sendErr == nil && resp != nil && !retryStatus(resp.StatusCode) {
		result, err := c.readAttempt(ctx, req, resp, known)
		if errors.Is(err, ErrStreamBroken) {
			return c.retryBroken(ctx, req, retries, err)
		}
		// Status, items, and usage are discarded so a later observer cannot treat them as auth.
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
		return false, Response{}, retryLimitResult()
	}
	if err := c.opts.Wait(ctx, delay); err != nil {
		return false, Response{}, err
	}
	return true, Response{}, nil
}

// Unrecorded retransmissions would escape the caller's refresh cost budget.
func (c *Client) finishRefresh(ctx context.Context, req Request, resp *http.Response, sendErr error, known []string) (Response, error) {
	if sendErr != nil {
		closeResponse(resp)
		return Response{}, fmt.Errorf("send cache refresh: %w", ErrProviderUnavailable)
	}
	return c.readAttempt(ctx, req, resp, known)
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

func (c *Client) send(ctx context.Context, run, model string, body []byte) (*http.Response, authValues, error) {
	sent := c.auth.credentials()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sent.endpoint(c.opts.URL, model), bytes.NewReader(body))
	if err != nil {
		return nil, authValues{}, fmt.Errorf("invalid model endpoint")
	}
	for key, value := range c.opts.Headers(run) {
		req.Header.Set(key, value)
	}
	// These transport headers are required regardless of the protocol hook.
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	response, err := c.authorized(ctx, req, &sent)
	return response, sent, err
}

func (c *Client) readResponse(ctx context.Context, resp *http.Response, secrets []string, observer StreamObserver) (Response, error) {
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
	result, err := c.opts.Decode(resp.Body, observer)
	if observerFailed(err) {
		return Response{}, err
	}
	if ctx.Err() != nil {
		return Response{}, ctx.Err()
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
