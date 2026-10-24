package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
)

const judgeModelsURL = "https://api.typesafe.ai/v1/models"

// Checked with GET /v1/models and stored in typesafe-auth.json; the key never reaches a response or an error (§13.2).
func (c *consoleControl) judgeKey(ctx context.Context, data []byte) (consoleRow, int, error) {
	language := lang.Current()
	var input struct {
		Key string `json:"key"`
	}
	if decodeConsole(data, &input) != nil || input.Key == "" || len(input.Key) > 1024 {
		return nil, 400, errors.New(lang.Text(language, "API 키 형식 오류"))
	}
	for _, r := range input.Key {
		if r <= ' ' || r > '~' {
			return nil, 400, errors.New(lang.Text(language, "API 키 형식 오류"))
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.judgeModels, nil)
	if err != nil {
		return nil, 500, errors.New(lang.Text(language, "TypeSafe 키 확인 실패"))
	}
	req.Header.Set("Authorization", "Bearer "+input.Key)
	// A redirect is not a key check: its 3xx is the answer, not the landing page.
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 502, errors.New(lang.Text(language, "TypeSafe 연결 실패"))
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, 400, fmt.Errorf(lang.Text(language, "TypeSafe 키 확인 실패 (HTTP %d)"), resp.StatusCode)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if writeConfigJSON(settingsDir(c.home), "typesafe-auth.json", map[string]string{"api_key": input.Key}) != nil {
		return nil, 500, errors.New(lang.Text(language, "TypeSafe 키 저장 실패"))
	}
	return consoleRow{}, 200, nil
}

// Deletes the key or writes the judge.json toggle; the running engine reads both on its next judge call (§12.9).
func (c *consoleControl) judgeSet(path string, data []byte) (consoleRow, int, error) {
	language := lang.Current()
	var input struct {
		Enabled *bool `json:"enabled"`
	}
	// Delete takes only {}; the toggle needs a bool.
	if path == "/judge/delete" && decodeConsole(data, &struct{}{}) != nil || path == "/judge/enabled" && (decodeConsole(data, &input) != nil || input.Enabled == nil) {
		return nil, 400, errors.New(lang.Text(language, "Jev 요청 형식 오류"))
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	dir := settingsDir(c.home)
	if path == "/judge/delete" {
		if err := os.Remove(filepath.Join(dir, "typesafe-auth.json")); err != nil && !os.IsNotExist(err) {
			return nil, 500, errors.New(lang.Text(language, "TypeSafe 키 삭제 실패"))
		}
		return consoleRow{}, 200, nil
	}
	if writeConfigJSON(dir, "judge.json", map[string]bool{"enabled": *input.Enabled}) != nil {
		return nil, 500, errors.New(lang.Text(language, "Jev 설정 저장 실패"))
	}
	return consoleRow{"enabled": *input.Enabled}, 200, nil
}
