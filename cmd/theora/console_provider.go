package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"regexp"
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
	if name == "coral" {
		return nil, 400, errors.New("Coral은 API 키로 연결한다")
	}
	if !loginProviderName(name) {
		return nil, 400, errors.New("provider must be codex, claude, xai, or coral")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.login {
		return nil, 409, errors.New("로그인이 진행 중이다")
	}
	c.login = true
	c.signals.change(c.project, []string{"login"})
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
		c.signals.change(c.project, []string{"login"})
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

// providerKey validates access before saving; upstream bodies never reach the UI.
func (c *consoleControl) providerKey(ctx context.Context, data []byte) (consoleRow, int, error) {
	var input struct {
		Provider, Key string
		WorkspaceID   json.RawMessage `json:"workspace_id"`
	}
	if decodeConsole(data, &input) != nil || (input.Provider != "claude" && input.Provider != "coral") {
		return nil, 400, errors.New("API 키 요청 형식 오류")
	}
	input.Key = strings.TrimSpace(input.Key)
	n := utf8.RuneCountInString(input.Key)
	if n < 20 || n > 512 || strings.IndexFunc(input.Key, unicode.IsSpace) >= 0 {
		return nil, 400, errors.New("API 키 형식 오류")
	}
	workspace := ""
	if len(input.WorkspaceID) > 0 {
		if input.Provider == "coral" {
			return nil, 400, errors.New("Coral은 워크스페이스 ID를 쓰지 않는다")
		}
		if err := json.Unmarshal(input.WorkspaceID, &workspace); err != nil {
			return nil, 400, errors.New("워크스페이스 ID 형식 오류")
		}
		workspace = strings.TrimSpace(workspace)
	}
	if workspace != "" && !regexp.MustCompile(`^wrkspc_[A-Za-z0-9]+$`).MatchString(workspace) {
		return nil, 400, errors.New("워크스페이스 ID 형식 오류: Console의 Workspaces에서 wrkspc_로 시작하는 ID를 복사하세요")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if status, err := c.checkProviderKey(ctx, input.Provider, input.Key, workspace); err != nil {
		return nil, status, err
	}
	c.mu.Lock()
	err := addAccount(ctx, input.Provider, c.project, func(_ context.Context, temp string) error {
		fields := map[string]string{"provider": input.Provider, "api_key": input.Key}
		if workspace != "" {
			fields["workspace_id"] = workspace
		}
		return writeConfigJSON(filepath.Dir(temp), filepath.Base(temp), fields)
	})
	c.mu.Unlock()
	if err != nil {
		return nil, 500, errors.New("API 키 저장 실패")
	}
	connectProjectWake(c.project, c.wake)
	return consoleRow{}, 200, nil
}

func (c *consoleControl) checkProviderKey(ctx context.Context, provider, key, workspace string) (int, error) {
	url := c.claudeModels
	if provider == "coral" {
		url = c.coralModels
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 500, errors.New("API 키 확인 실패")
	}
	if provider == "coral" {
		req.Header.Set("Authorization", "Bearer "+key)
	} else {
		req.Header.Set("x-api-key", key)
		req.Header.Set("anthropic-version", "2023-06-01")
		if workspace != "" {
			req.Header.Set("anthropic-workspace-id", workspace)
		}
	}
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return 502, errors.New("API 키 연결 실패")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return claudeKeyRejection(resp)
	}
	return 200, nil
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
