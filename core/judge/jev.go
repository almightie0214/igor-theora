package judge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
)

var defaultClient = sync.OnceValue(func() *http.Client { return codex.NewHTTPClient(120 * time.Second) })

func jevKey(profile string) (string, error) {
	dir, err := config.SecretsDir(profile)
	if err != nil {
		return "", err
	}
	raw, err := fileio.ReadFile(filepath.Join(dir, "typesafe-auth.json"))
	if errors.Is(err, os.ErrNotExist) {
		return "", errors.New("typesafe 키 없음")
	}
	if err != nil {
		return "", errors.New("typesafe 키 읽기 실패")
	}
	var auth struct {
		Key string `json:"api_key"`
	}
	if len(bytes.TrimSpace(raw)) != 0 && json.Unmarshal(raw, &auth) != nil {
		return "", errors.New("typesafe 키 파일 형식 오류")
	}
	if strings.TrimSpace(auth.Key) == "" {
		return "", errors.New("typesafe 키 없음")
	}
	return strings.TrimSpace(auth.Key), nil
}

func (c Checker) jev(ctx context.Context, model string, state any, q map[string]question) (scores, error) {
	key, err := jevKey(c.Profile)
	if err != nil {
		return nil, err
	}
	for {
		values, usage, status, err := c.systemBatch(ctx, model, key, state, q)
		if c.Usage != nil && usage != (codex.Usage{}) {
			if e := c.Usage(codex.Response{Provider: "typesafe", Model: model, Account: "typesafe", Usage: usage}); e != nil {
				return nil, fmt.Errorf("사용량 기록 실패: %w", e)
			}
		}
		if status == http.StatusUnauthorized {
			return nil, errors.New("typesafe 키가 거부됨")
		}
		if err == nil || ctx.Err() != nil || model == "jev-latest" {
			return values, err
		}
		model = "jev-latest"
	}
}

func (c Checker) systemBatch(ctx context.Context, model, key string, state any, q map[string]question) (scores, codex.Usage, int, error) {
	var usage codex.Usage
	body, err := json.Marshal(map[string]any{"state": state, "model": model, "questions": q})
	if err != nil {
		return nil, usage, 0, errors.New("판정 입력 오류")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.typesafe.ai/v1/systemone", bytes.NewReader(body))
	if err != nil {
		return nil, usage, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	client := c.Client
	if client == nil {
		client = defaultClient()
	}
	isolated := *client
	isolated.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := isolated.Do(req)
	if err != nil {
		return nil, usage, 0, errors.New("판정 연결 실패")
	}
	defer resp.Body.Close()
	// Only the status is safe to surface; error bodies can echo the credential or untrusted state.
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, usage, resp.StatusCode, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	const limit = 2 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(data) > limit {
		return nil, usage, 0, errors.New("판정 응답 읽기 실패")
	}
	var result struct {
		Answers map[string]struct {
			Noul *float64 `json:"noul"`
		} `json:"answers"`
		Usage struct {
			Input  *int `json:"input_tokens"`
			Output *int `json:"output_tokens"`
		} `json:"usage"`
	}
	if json.Unmarshal(data, &result) != nil {
		return nil, usage, 0, errors.New("판정 응답 형식 오류")
	}
	if v := result.Usage.Input; v != nil {
		usage.Input, usage.Known.Input = *v, true
	}
	if v := result.Usage.Output; v != nil {
		usage.Output, usage.Known.Output = *v, true
	}
	values := scores{}
	for id, answer := range result.Answers {
		values[id] = answer.Noul
	}
	if !values.valid(q) {
		return nil, usage, 0, errors.New("판정 응답 형식 오류")
	}
	return values, usage, 0, nil
}
