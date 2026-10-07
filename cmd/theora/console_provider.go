package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
)

func authPath(project, provider string) string {
	return filepath.Join(project, ".theora", "config", provider+"-auth.json")
}

func (c *consoleControl) provider(ctx context.Context, path string, data []byte) (consoleRow, int, error) {
	var input struct {
		Provider string `json:"provider"`
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	name := input.Provider
	if name != "codex" && name != "claude" && name != "xai" {
		return nil, 400, errors.New("provider must be codex, claude, or xai")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.login {
		return nil, 409, errors.New("로그인이 진행 중이다")
	}
	if path == "/provider/disconnect" {
		err := codex.Logout(authPath(c.project, name))
		return consoleRow{}, statusForError(err), err
	}
	if _, err := os.Stat(authPath(c.project, name)); err == nil {
		return nil, 409, codex.ErrAlreadyLoggedIn
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, 500, err
	}
	c.login = true
	urls, done := make(chan string, 1), make(chan error, 1)
	go func() {
		err := c.loginRun(c.ctx, name, c.project, loginURLWriter{urls})
		c.mu.Lock()
		c.login = false
		c.mu.Unlock()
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
