package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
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

// Nouls sends bounded batches, retaining usage for completed requests on error.
func (j Judge) Nouls(ctx context.Context, state string, qs []JudgeQuestion) (map[string]float64, JudgeUsage, error) {
	answers := make(map[string]float64, len(qs))
	usage := JudgeUsage{}
	seen := map[string]bool{}
	for _, q := range qs {
		if q.ID == "" || seen[q.ID] {
			return nil, usage, fmt.Errorf("judge question IDs must be nonempty and unique")
		}
		seen[q.ID] = true
	}
	for start := 0; start < len(qs); start += 40 {
		end := min(start+40, len(qs))
		batch, tokens, err := j.noulBatch(ctx, state, qs[start:end])
		usage.Requests++
		usage.InputTokens += tokens
		if err != nil {
			return nil, usage, err
		}
		for id, value := range batch {
			answers[id] = value
		}
	}
	return answers, usage, nil
}

func (j Judge) noulBatch(ctx context.Context, state string, qs []JudgeQuestion) (map[string]float64, int, error) {
	questions := map[string]noulQuestion{}
	for _, q := range qs {
		questions[q.ID] = noulQuestion{"noul", q.Instructions, map[string]string{"true": q.True, "false": q.False}}
	}
	body, err := json.Marshal(struct {
		State     string                  `json:"state"`
		Model     string                  `json:"model"`
		Questions map[string]noulQuestion `json:"questions"`
	}{state, j.Model, questions})
	if err != nil {
		return nil, 0, fmt.Errorf("encode judge request")
	}
	data, err := j.post(ctx, body)
	if err != nil {
		return nil, 0, err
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
		return nil, 0, j.responseError("invalid JSON", data)
	}
	answers := map[string]float64{}
	for _, q := range qs {
		value := response.Answers[q.ID].Noul
		if value == nil || math.IsNaN(*value) || *value < 0 || *value > 1 {
			return nil, response.Usage.InputTokens, j.responseError("missing or invalid answer", data)
		}
		answers[q.ID] = *value
	}
	return answers, response.Usage.InputTokens, nil
}

// JudgeChoice is one choice question; Options maps each option id to its
// description and becomes the question criteria.
type JudgeChoice struct {
	ID           string
	Instructions string
	Options      map[string]string
}

// Choice asks one choice question and returns the chosen option and its
// probability. A chosen value outside the options or a missing answer is an error.
func (j Judge) Choice(ctx context.Context, state string, q JudgeChoice) (string, float64, JudgeUsage, error) {
	usage := JudgeUsage{}
	if q.ID == "" || len(q.Options) == 0 {
		return "", 0, usage, fmt.Errorf("judge choice needs an id and options")
	}
	body, err := json.Marshal(struct {
		State     string                  `json:"state"`
		Model     string                  `json:"model"`
		Questions map[string]noulQuestion `json:"questions"`
	}{state, j.Model, map[string]noulQuestion{q.ID: {"choice", q.Instructions, q.Options}}})
	if err != nil {
		return "", 0, usage, fmt.Errorf("encode judge request")
	}
	usage.Requests = 1
	data, err := j.post(ctx, body)
	if err != nil {
		return "", 0, usage, err
	}
	var response struct {
		Answers map[string]struct {
			Choice        *string            `json:"choice"`
			Probabilities map[string]float64 `json:"probabilities"`
		} `json:"answers"`
		Usage struct {
			InputTokens int `json:"input_tokens"`
		} `json:"usage"`
	}
	if json.Unmarshal(data, &response) != nil {
		return "", 0, usage, j.responseError("invalid JSON", data)
	}
	usage.InputTokens = response.Usage.InputTokens
	answer := response.Answers[q.ID]
	if answer.Choice == nil {
		return "", 0, usage, j.responseError("missing choice", data)
	}
	choice := *answer.Choice
	p, ok := answer.Probabilities[choice]
	if _, known := q.Options[choice]; !known || !ok || math.IsNaN(p) || p < 0 || p > 1 {
		return "", 0, usage, j.responseError("invalid choice", data)
	}
	return choice, p, usage, nil
}

func (j Judge) post(ctx context.Context, body []byte) ([]byte, error) {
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
		return nil, j.responseError("response too large", data)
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
