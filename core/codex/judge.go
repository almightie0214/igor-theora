package codex

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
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
	Google          bool
	Batch           func(context.Context, any, map[string]JudgeImage, []JudgeQuestion) ([]byte, []RequestUsage, error)
}

type JudgeQuestion struct {
	ID           string
	Instructions string
	True, False  string
}

// Callers stop judging only on 401, and the text holds no key.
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

// State or question text refers to it by the key of the images map (§12.9).
type JudgeImage struct {
	Format string
	Data   []byte
}

type judgeAsset struct {
	Type       string `json:"type"`
	Format     string `json:"format"`
	DataBase64 string `json:"data_base64"`
}

func (j Judge) Nouls(ctx context.Context, state string, qs []JudgeQuestion) (map[string]float64, []RequestUsage, error) {
	return j.NoulsImages(ctx, state, nil, qs)
}

// Retains usage for requests that completed before the error.
func (j Judge) NoulsImages(ctx context.Context, state any, images map[string]JudgeImage, qs []JudgeQuestion) (map[string]float64, []RequestUsage, error) {
	answers := make(map[string]float64, len(qs))
	var usage []RequestUsage
	batchSize := 40
	if err := j.validateInput(state, images, qs); err != nil {
		return nil, usage, err
	}
	if j.Google {
		batchSize = 1000
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	var mu sync.Mutex
	var firstErr error
	slots := make(chan struct{}, 4)
batches:
	for start := 0; start < len(qs); start += batchSize {
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			break batches
		}
		if ctx.Err() != nil {
			<-slots
			break
		}
		batchQs := qs[start:min(start+batchSize, len(qs))]
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			batch, spent, err := j.noulBatch(ctx, state, images, batchQs)
			mu.Lock()
			defer mu.Unlock()
			usage = append(usage, spent...)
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

func (j Judge) validateInput(state any, images map[string]JudgeImage, qs []JudgeQuestion) error {
	if j.Google {
		if _, ok := state.(string); !ok || len(images) > 0 {
			return fmt.Errorf("Google judge requires string input without images")
		}
	}
	seen := map[string]bool{}
	for _, q := range qs {
		if q.ID == "" || seen[q.ID] {
			return fmt.Errorf("judge question IDs must be nonempty and unique")
		}
		seen[q.ID] = true
	}
	for ref, image := range images {
		if image.Format == "" || len(image.Data) == 0 {
			return fmt.Errorf("judge image %q needs format and data", ref)
		}
	}
	return nil
}

func (j Judge) noulBatch(ctx context.Context, state any, images map[string]JudgeImage, qs []JudgeQuestion) (_ map[string]float64, usage []RequestUsage, err error) {
	defer func() {
		if j.Batch == nil && err != nil {
			for i := range usage {
				usage[i].Failed = true
			}
		}
	}()
	var values map[string]*float64
	var data []byte
	if j.Batch != nil {
		data, usage, err = j.Batch(ctx, state, images, qs)
		if err == nil && json.Unmarshal(data, &values) != nil {
			err = j.responseError("invalid JSON", data)
		}
	} else if j.Google {
		values, usage, data, err = j.googleBatch(ctx, state, qs)
	} else {
		values, usage, data, err = j.systemBatch(ctx, state, images, qs)
	}
	if err != nil {
		return nil, usage, err
	}
	answers := make(map[string]float64, len(qs))
	for _, q := range qs {
		value := values[q.ID]
		if value == nil || math.IsNaN(*value) || *value < 0 || *value > 1 {
			return nil, usage, j.responseError("missing or invalid answer", data)
		}
		answers[q.ID] = *value
	}
	return answers, usage, nil
}

func (j Judge) systemBatch(ctx context.Context, state any, images map[string]JudgeImage, qs []JudgeQuestion) (map[string]*float64, []RequestUsage, []byte, error) {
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
		return nil, nil, nil, fmt.Errorf("encode judge request")
	}
	data, usage, err := j.post(ctx, body, len(images) > 0)
	if err != nil {
		return nil, usage, data, err
	}
	var response struct {
		Answers map[string]struct {
			Noul *float64 `json:"noul"`
		} `json:"answers"`
		Usage struct {
			InputTokens  *int `json:"input_tokens"`
			OutputTokens *int `json:"output_tokens"`
		} `json:"usage"`
	}
	if json.Unmarshal(data, &response) != nil {
		return nil, usage, data, j.responseError("invalid JSON", data)
	}
	values := make(map[string]*float64, len(response.Answers))
	for id, answer := range response.Answers {
		values[id] = answer.Noul
	}
	if response.Usage.InputTokens != nil {
		usage[0].Usage.Input, usage[0].Usage.Known.Input = *response.Usage.InputTokens, true
	}
	if response.Usage.OutputTokens != nil {
		usage[0].Usage.Output, usage[0].Usage.Known.Output = *response.Usage.OutputTokens, true
	}
	return values, usage, data, nil
}

func (j Judge) post(ctx context.Context, body []byte, images bool) ([]byte, []RequestUsage, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	endpoint := j.URL
	if endpoint == "" {
		endpoint = "https://api.typesafe.ai/v1/systemone"
		if j.Google {
			endpoint = "https://generativelanguage.googleapis.com/v1beta/decisions"
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, nil, fmt.Errorf("create judge request")
	}
	req.Header.Set("Content-Type", "application/json")
	if images {
		req.Header.Set("TypeSafe-Danger-Zone-Images", "true")
	}
	if j.Key != "" {
		if j.Google {
			req.Header.Set("x-goog-api-key", j.Key)
		} else {
			req.Header.Set("Authorization", "Bearer "+j.Key)
		}
	}
	client := j.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	// A redirect must never carry credentials to a different endpoint.
	isolated := *client
	isolated.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	usage := []RequestUsage{{Model: j.Model}}
	resp, err := isolated.Do(req)
	if err != nil {
		return nil, usage, fmt.Errorf("judge request failed")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024+1))
	if err != nil {
		return nil, usage, fmt.Errorf("read judge response failed")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, usage, &JudgeStatusError{Status: resp.StatusCode, text: j.responseError(fmt.Sprintf("HTTP %d", resp.StatusCode), data).Error()}
	}
	if len(data) > 2*1024*1024 {
		return data, usage, j.responseError("response too large", data)
	}
	return data, usage, nil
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
