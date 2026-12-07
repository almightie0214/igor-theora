package codex

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var (
	ErrDeviceDenied  = errors.New("device login access denied")
	ErrDeviceExpired = errors.New("device login code expired")
)

type deviceCode struct {
	Device   string `json:"device_code"`
	User     string `json:"user_code"`
	URL      string `json:"verification_uri_complete"`
	Expires  int64  `json:"expires_in"`
	Interval int64  `json:"interval"`
}

const xaiClientID = "b1a00492-073a-47ea-816f-4c329264a828"

const (
	xaiDeviceURL = "https://auth.x.ai/oauth2/device/code"
	xaiTokenURL  = "https://auth.x.ai/oauth2/token"
)

// Does not use CLI credentials.
func LoginDevice(ctx context.Context, path string, show func(url, code string) error) (*Auth, error) {
	if err := authAbsent(path); err != nil {
		return nil, err
	}
	client := NewHTTPClient(30 * time.Second)
	defer client.CloseIdleConnections()
	code, err := requestDeviceCode(ctx, client)
	if err != nil {
		return nil, err
	}
	// The server sets how long the person has to approve the code.
	ctx, cancel := context.WithTimeout(ctx, time.Duration(code.Expires)*time.Second)
	defer cancel()
	if err := show(code.URL, code.User); err != nil {
		return nil, errors.New("show device authorization failed")
	}
	auth, err := pollDevice(ctx, client, path, code)
	if errors.Is(err, context.DeadlineExceeded) {
		return nil, ErrLoginTimeout
	}
	return auth, err
}

func requestDeviceCode(ctx context.Context, client *http.Client) (deviceCode, error) {
	var code deviceCode
	form := url.Values{"client_id": {xaiClientID}, "scope": {"openid profile email offline_access grok-cli:access api:access"}}
	status, err := devicePost(ctx, client, xaiDeviceURL, form, &code)
	if err != nil {
		return code, err
	}
	if status != http.StatusOK {
		return code, errors.New("device authorization rejected")
	}
	if code.Device == "" || code.User == "" || code.URL == "" {
		return code, errors.New("incomplete device authorization")
	}
	if code.Expires == 0 {
		code.Expires = 600
	}
	if code.Interval < 5 {
		code.Interval = 5
	}
	if code.Expires < 0 || code.Expires > int64((1<<63-1)/time.Second) || code.Interval > int64((1<<63-1)/time.Second)-5 {
		return code, errors.New("invalid device authorization duration")
	}
	return code, nil
}

func pollDevice(ctx context.Context, client *http.Client, path string, code deviceCode) (*Auth, error) {
	interval := time.Duration(code.Interval) * time.Second
	form := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}, "client_id": {xaiClientID}, "device_code": {code.Device}}
	for {
		if err := wait(ctx, interval); err != nil {
			return nil, err
		}
		var result struct {
			tokenResponse
			Error string `json:"error"`
		}
		status, err := devicePost(ctx, client, xaiTokenURL, form, &result)
		if err != nil {
			return nil, err
		}
		switch result.Error {
		case "authorization_pending":
			continue
		case "slow_down":
			if interval < time.Duration(1<<63-1)-5*time.Second {
				interval += 5 * time.Second
			}
			continue
		case "access_denied":
			return nil, ErrDeviceDenied
		case "expired_token":
			return nil, ErrDeviceExpired
		case "":
			if status == http.StatusOK {
				return deviceAuth(ctx, path, result.tokenResponse)
			}
		}
		return nil, errors.New("device token exchange rejected")
	}
}

func devicePost(ctx context.Context, client *http.Client, endpoint string, form url.Values, result any) (int, error) {
	// The client's read idle deadline ends a stalled request; no fixed limit on top.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return 0, errors.New("invalid device endpoint")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		return 0, errors.New("device request failed")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 65537))
	if err != nil || len(data) > 65536 || json.Unmarshal(data, result) != nil {
		return 0, errors.New("invalid device response")
	}
	return resp.StatusCode, nil
}

func deviceAuth(ctx context.Context, path string, token tokenResponse) (*Auth, error) {
	if token.AccessToken == "" || token.RefreshToken == "" || token.ExpiresIn <= 0 || token.ExpiresIn > int64((1<<63-1)/time.Second) {
		return nil, errors.New("incomplete device token response")
	}
	subject, err := deviceSubject(token.IDToken)
	if err != nil {
		return nil, err
	}
	email, _ := EmailFromJWT(token.IDToken)
	auth := &Auth{Provider: "xai", AccessToken: token.AccessToken, RefreshToken: token.RefreshToken, IDToken: token.IDToken, AccountID: subject, Email: email,
		ExpiresAt: time.Now().Add(time.Duration(token.ExpiresIn) * time.Second), path: path}
	return persistLogin(ctx, auth)
}

func deviceSubject(token string) (string, error) {
	if token == "" {
		return "", nil
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return "", errors.New("invalid device ID token")
	}
	data, err := base64.RawURLEncoding.DecodeString(parts[1])
	var claims struct {
		Sub string `json:"sub"`
	}
	if err != nil || json.Unmarshal(data, &claims) != nil {
		return "", errors.New("invalid device ID claims")
	}
	return claims.Sub, nil
}
