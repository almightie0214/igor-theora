package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"time"
)

const judgeModelsURL = "https://api.typesafe.ai/v1/models"

// judgeKey checks a TypeSafe API key with GET /v1/models and stores it in
// typesafe-auth.json (§17.41). The key never reaches a response or an error.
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
