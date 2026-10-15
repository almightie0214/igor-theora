package main

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"time"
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
