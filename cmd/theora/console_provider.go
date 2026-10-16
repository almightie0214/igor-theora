package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type consoleLoginError struct {
	Provider string    `json:"provider"`
	Message  string    `json:"message"`
	At       time.Time `json:"at"`
}

func authPath(project, provider string) string {
	return filepath.Join(project, ".theora", "config", provider+"-auth.json")
}

func (c *consoleControl) provider(ctx context.Context, path string, data []byte) (consoleRow, int, error) {
	if path == "/provider/key" {
		return c.providerKey(ctx, data)
	}
	if path == "/provider/disconnect" {
		return c.disconnect(data)
	}
	if path == "/provider/order" {
		return c.order(data)
	}
	var input struct {
		Provider string `json:"provider"`
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	name := input.Provider
	if !loginProviderName(name) {
		return nil, 400, errors.New("provider must be codex, claude, or xai")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.login {
		return nil, 409, errors.New("로그인이 진행 중이다")
	}
	c.login = true
	urls, done := make(chan string, 1), make(chan error, 1)
	go func() {
		err := c.loginRun(c.ctx, name, c.project, loginURLWriter{urls})
		c.mu.Lock()
		c.login = false
		if err != nil {
			message := strings.NewReplacer("\n", " ", "\r", " ").Replace(err.Error())
			c.loginError = &consoleLoginError{Provider: name, Message: message, At: c.now().UTC()}
		}
		c.mu.Unlock()
		if err == nil {
			connectProjectWake(c.project, c.wake)
		}
		c.signals.publish(1)
		done <- err
	}()
	// Release the mutex while awaiting the initial URL or startup failure.
	c.mu.Unlock()
	defer c.mu.Lock()
	select {
	case output := <-urls:
		return loginURLRow(name, output), 200, nil
	case err := <-done:
		// Even a fast completion must return the URL/code already shown.
		select {
		case output := <-urls:
			return loginURLRow(name, output), 200, nil
		default:
			return consoleRow{}, statusForError(err), err
		}
	case <-ctx.Done():
		return nil, 500, ctx.Err()
	}
}

// providerKey verifies only status, never includes the response body or key in errors.
func (c *consoleControl) providerKey(ctx context.Context, data []byte) (consoleRow, int, error) {
	var input struct{ Provider, Key string }
	if decodeConsole(data, &input) != nil || input.Provider != "claude" {
		return nil, 400, errors.New("claude API 키 요청 형식 오류")
	}
	input.Key = strings.TrimSpace(input.Key)
	n := utf8.RuneCountInString(input.Key)
	if n < 20 || n > 512 || strings.IndexFunc(input.Key, unicode.IsSpace) >= 0 {
		return nil, 400, errors.New("API 키 형식 오류")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.claudeModels, nil)
	if err != nil {
		return nil, 500, errors.New("Claude 키 확인 실패")
	}
	req.Header.Set("x-api-key", input.Key)
	req.Header.Set("anthropic-version", "2023-06-01")
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 502, errors.New("Claude 연결 실패")
	}
	resp.Body.Close()
	switch resp.StatusCode {
	case 200:
	case 401, 403:
		return nil, 400, errors.New("키가 거부됐습니다")
	default:
		return nil, 502, fmt.Errorf("Claude 키 확인 실패 (HTTP %d)", resp.StatusCode)
	}
	c.mu.Lock()
	err = addAccount(ctx, "claude", c.project, func(_ context.Context, temp string) error {
		return writeConfigJSON(filepath.Dir(temp), filepath.Base(temp), map[string]string{"provider": "claude", "api_key": input.Key})
	})
	c.mu.Unlock()
	if err != nil {
		return nil, 500, errors.New("Claude 키 저장 실패")
	}
	connectProjectWake(c.project, c.wake)
	return consoleRow{}, 200, nil
}

func loginURLRow(provider, output string) consoleRow {
	lines := strings.SplitN(output, "\n", 2)
	result := consoleRow{"url": lines[0]}
	if provider == "xai" && len(lines) == 2 {
		result["code"] = lines[1]
	}
	return result
}

type loginURLWriter struct{ urls chan string }

func (w loginURLWriter) Write(data []byte) (int, error) {
	select {
	case w.urls <- strings.TrimSpace(string(data)):
	default:
	}
	return len(data), nil
}

func statusForError(err error) int {
	if err != nil {
		return 500
	}
	return 200
}
