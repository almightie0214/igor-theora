package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

const judgeModelsURL = "https://api.typesafe.ai/v1/models"

// judgeKey checks a TypeSafe API key with GET /v1/models and stores it in
// typesafe-auth.json (§17.42). The key never reaches a response or an error.
func (c *consoleControl) judgeKey(ctx context.Context, data []byte) (consoleRow, int, error) {
	var input struct {
		Key string `json:"key"`
	}
	if decodeConsole(data, &input) != nil || input.Key == "" || len(input.Key) > 1024 {
		return nil, 400, errors.New("API 키 형식 오류")
	}
	for _, r := range input.Key {
		if r <= ' ' || r > '~' {
			return nil, 400, errors.New("API 키 형식 오류")
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.judgeModels, nil)
	if err != nil {
		return nil, 500, errors.New("TypeSafe 키 확인 실패")
	}
	req.Header.Set("Authorization", "Bearer "+input.Key)
	// A redirect is not a key check: its 3xx is the answer, not the landing page.
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 502, errors.New("TypeSafe 연결 실패")
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, 400, fmt.Errorf("TypeSafe 키 확인 실패 (HTTP %d)", resp.StatusCode)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if writeConfigJSON(filepath.Join(c.project, ".theora", "config"), "typesafe-auth.json", map[string]string{"api_key": input.Key}) != nil {
		return nil, 500, errors.New("TypeSafe 키 저장 실패")
	}
	return consoleRow{}, 200, nil
}

// judgeSet deletes the key or writes the judge.json toggle (§17.43); the
// running engine reads both on its next judge call.
func (c *consoleControl) judgeSet(path string, data []byte) (consoleRow, int, error) {
	var input struct {
		Enabled *bool `json:"enabled"`
	}
	// Delete takes only {}; the toggle needs a bool.
	if path == "/judge/delete" && decodeConsole(data, &struct{}{}) != nil || path == "/judge/enabled" && (decodeConsole(data, &input) != nil || input.Enabled == nil) {
		return nil, 400, errors.New("Jev 요청 형식 오류")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	dir := filepath.Join(c.project, ".theora", "config")
	if path == "/judge/delete" {
		if err := os.Remove(filepath.Join(dir, "typesafe-auth.json")); err != nil && !os.IsNotExist(err) {
			return nil, 500, errors.New("TypeSafe 키 삭제 실패")
		}
		return consoleRow{}, 200, nil
	}
	if writeConfigJSON(dir, "judge.json", map[string]bool{"enabled": *input.Enabled}) != nil {
		return nil, 500, errors.New("Jev 설정 저장 실패")
	}
	return consoleRow{"enabled": *input.Enabled}, 200, nil
}
