package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const deviceBase = "https://auth.openai.com/api/accounts/deviceauth/"

func LoginDevice(ctx context.Context, opts LoginOptions) (*Auth, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	var code struct {
		ID       string `json:"device_auth_id"`
		User     string `json:"user_code"`
		Interval json.RawMessage
	}
	client := *opts.Client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	_, err := devicePost(ctx, &client, "usercode", map[string]string{"client_id": opts.Config.ClientID}, &code)
	if err != nil {
		return nil, err
	}
	if code.ID == "" || code.User == "" {
		return nil, errors.New("기기 로그인 코드가 없습니다")
	}
	interval, _ := strconv.Atoi(strings.Trim(string(code.Interval), "\""))
	if interval <= 0 || interval > 900 {
		interval = 5
	}
	if err = opts.Show("https://auth.openai.com/codex/device", code.User); err != nil {
		return nil, err
	}
	data := map[string]string{"device_auth_id": code.ID, "user_code": code.User}
	return pollDevice(ctx, &client, opts.Config, data, time.Duration(interval)*time.Second)
}

func pollDevice(ctx context.Context, client *http.Client, config PKCEConfig, data map[string]string, interval time.Duration) (*Auth, error) {
	for {
		var grant struct {
			Code     string `json:"authorization_code"`
			Verifier string `json:"code_verifier"`
		}
		status, err := devicePost(ctx, client, "token", data, &grant)
		if status == http.StatusForbidden || status == http.StatusNotFound {
			if err = wait(ctx, interval); errors.Is(err, context.DeadlineExceeded) {
				return nil, ErrLoginTimeout
			} else if err != nil {
				return nil, err
			}
			continue
		}
		if err != nil {
			return nil, err
		}
		if grant.Code == "" || grant.Verifier == "" {
			return nil, ErrAuthorizationCodeMissing
		}
		contentType, body := loginExchange(config, grant.Code, "https://auth.openai.com/deviceauth/callback", grant.Verifier)
		token, err := exchangeTokens(ctx, client, defaultTokenURL, contentType, body, 0)
		if err != nil {
			return nil, err
		}
		return loginAuth(token)
	}
}

func devicePost(ctx context.Context, client *http.Client, path string, fields map[string]string, reply any) (int, error) {
	body, _ := json.Marshal(fields)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, deviceBase+path, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, fmt.Errorf("기기 로그인 요청 실패 (HTTP %d)", resp.StatusCode)
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(reply) != nil {
		return resp.StatusCode, errors.New("기기 로그인 응답을 읽을 수 없습니다")
	}
	return resp.StatusCode, nil
}
