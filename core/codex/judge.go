package codex

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"
)

type Judge struct {
	Model, Key, URL string
	HTTP            *http.Client
}

type JudgeQuestion struct {
	ID           string
	Instructions string
	True, False  string
}

type JudgeUsage struct {
	Requests    int `json:"requests"`
	InputTokens int `json:"input_tokens"`
}

// JudgeStatusError is a non-2xx judge response. Callers stop judging on 401;
// 429 and 529 fail only that request. The text holds no key.
type JudgeStatusError struct {
	Status int
	text   string
}

func (e *JudgeStatusError) Error() string { return e.text }

type noulQuestion struct {
	Type         string            `json:"type"`
	Instructions string            `json:"instructions"`
	Criteria     map[string]string `json:"criteria"`
}

// JudgeImage is an image sent with a judge request. State or question text
// refers to it by the key of the images map (§12.9).
type JudgeImage struct {
	Format string
	Data   []byte
}

// judgeAsset is the request form of one image: a png/jpeg with standard base64 data.
type judgeAsset struct {
	Type       string `json:"type"`
	Format     string `json:"format"`
	DataBase64 string `json:"data_base64"`
}

// Nouls sends bounded batches without images, retaining usage for completed requests on error.
func (j Judge) Nouls(ctx context.Context, state string, qs []JudgeQuestion) (map[string]float64, JudgeUsage, error) {
	return j.NoulsImages(ctx, state, nil, qs)
}

// NoulsImages sends bounded batches with images in the top-level assets map,
// retaining usage for completed requests on error.
func (j Judge) NoulsImages(ctx context.Context, state any, images map[string]JudgeImage, qs []JudgeQuestion) (map[string]float64, JudgeUsage, error) {
	answers := make(map[string]float64, len(qs))
	usage := JudgeUsage{}
	seen := map[string]bool{}
	for _, q := range qs {
		if q.ID == "" || seen[q.ID] {
			return nil, usage, fmt.Errorf("judge question IDs must be nonempty and unique")
		}
		seen[q.ID] = true
	}
	for ref, image := range images {
		if image.Format == "" || len(image.Data) == 0 {
			return nil, usage, fmt.Errorf("judge image %q needs format and data", ref)
		}
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	var mu sync.Mutex
	var firstErr error
	slots := make(chan struct{}, 4)
batches:
	for start := 0; start < len(qs); start += 40 {
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			break batches
		}
		if ctx.Err() != nil {
			<-slots
			break
		}
		batchQs := qs[start:min(start+40, len(qs))]
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			batch, tokens, completed, err := j.noulBatch(ctx, state, images, batchQs)
			mu.Lock()
			defer mu.Unlock()
			// Canceled requests have no completed response to account for.
			if completed {
				usage.Requests++
				usage.InputTokens += tokens
			}
			if err != nil {
				if firstErr == nil {
					firstErr = err
					cancel()
				}
				return
			}
			for id, value := range batch {
				answers[id] = value
			}
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return nil, usage, firstErr
	}
	if ctx.Err() != nil {
		return nil, usage, ctx.Err()
	}
	return answers, usage, nil
}

func (j Judge) noulBatch(ctx context.Context, state any, images map[string]JudgeImage, qs []JudgeQuestion) (map[string]float64, int, bool, error) {
	questions := map[string]noulQuestion{}
	for _, q := range qs {
		questions[q.ID] = noulQuestion{"noul", q.Instructions, map[string]string{"true": q.True, "false": q.False}}
	}
	assets := make(map[string]judgeAsset, len(images))
	for ref, image := range images {
		assets[ref] = judgeAsset{"image", image.Format, base64.StdEncoding.EncodeToString(image.Data)}
	}
	body, err := json.Marshal(struct {
		State     any                     `json:"state"`
		Model     string                  `json:"model"`
		Assets    map[string]judgeAsset   `json:"assets,omitempty"`
		Questions map[string]noulQuestion `json:"questions"`
	}{state, j.Model, assets, questions})
	if err != nil {
		return nil, 0, false, fmt.Errorf("encode judge request")
	}
	data, err := j.post(ctx, body, len(images) > 0)
	if err != nil {
		var status *JudgeStatusError
		return nil, 0, len(data) > 0 || errors.As(err, &status), err
	}
	var response struct {
		Answers map[string]struct {
			Noul *float64 `json:"noul"`
		} `json:"answers"`
		Usage struct {
			InputTokens int `json:"input_tokens"`
		} `json:"usage"`
	}
	if json.Unmarshal(data, &response) != nil {
		return nil, 0, true, j.responseError("invalid JSON", data)
	}
	answers := map[string]float64{}
	for _, q := range qs {
		value := response.Answers[q.ID].Noul
		if value == nil || math.IsNaN(*value) || *value < 0 || *value > 1 {
			return nil, response.Usage.InputTokens, true, j.responseError("missing or invalid answer", data)
		}
		answers[q.ID] = *value
	}
	return answers, response.Usage.InputTokens, true, nil
}

func (j Judge) post(ctx context.Context, body []byte, images bool) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	endpoint := j.URL
	if endpoint == "" {
		endpoint = "https://api.typesafe.ai/v1/systemone"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create judge request")
	}
	req.Header.Set("Content-Type", "application/json")
	if images {
		req.Header.Set("TypeSafe-Danger-Zone-Images", "true")
	}
	if j.Key != "" {
		req.Header.Set("Authorization", "Bearer "+j.Key)
	}
	client := j.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("judge request failed")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024+1))
	if err != nil {
		return nil, fmt.Errorf("read judge response failed")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &JudgeStatusError{Status: resp.StatusCode, text: j.responseError(fmt.Sprintf("HTTP %d", resp.StatusCode), data).Error()}
	}
	if len(data) > 2*1024*1024 {
		return data, j.responseError("response too large", data)
	}
	return data, nil
}

func (j Judge) responseError(reason string, data []byte) error {
	// Redact before cutting: even a partially truncated echoed key must not leak.
	text := string(data)
	if j.Key != "" {
		text = strings.ReplaceAll(text, j.Key, "[redacted]")
		encoded, _ := json.Marshal(j.Key)
		text = strings.ReplaceAll(text, string(encoded[1:len(encoded)-1]), "[redacted]")
	}
	if len(text) > 200 {
		text = text[:200]
	}
	return fmt.Errorf("judge %s: %s", reason, text)
}
