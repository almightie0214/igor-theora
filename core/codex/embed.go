package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Embedder struct {
	Provider, Model, URL, Key string
	HTTP                      *http.Client
}

const maxEmbeddingDimensions = 8192

// Embed retains usage from completed requests even when a later batch fails.
func (e Embedder) Embed(ctx context.Context, texts []string, query bool) ([][]float32, []RequestUsage, error) {
	var usage []RequestUsage
	if e.Provider != "gemini" && e.Provider != "local" {
		return nil, usage, fmt.Errorf("unsupported embedding provider")
	}
	batchSize := len(texts)
	if e.Provider == "gemini" {
		batchSize = 100
	}
	vectors := make([][]float32, 0, len(texts))
	dimensions := 0
	for start := 0; start < len(texts); start += batchSize {
		batch := texts[start:min(start+batchSize, len(texts))]
		values, spent, err := e.embedBatch(ctx, batch, query)
		var valid [][]float32
		if err == nil {
			valid, err = validateEmbeddings(values, len(batch), &dimensions)
		}
		if err != nil {
			for i := range spent {
				spent[i].Failed = true
			}
		}
		usage = append(usage, spent...)
		if err != nil {
			return nil, usage, err
		}
		vectors = append(vectors, valid...)
	}
	return vectors, usage, nil
}

func (e Embedder) embedBatch(ctx context.Context, texts []string, query bool) ([][]*float32, []RequestUsage, error) {
	endpoint, body, err := e.embedRequest(texts, query)
	if err != nil {
		return nil, nil, err
	}
	data, usage, err := e.embedPost(ctx, endpoint, body, len(texts))
	if err != nil {
		return nil, usage, err
	}
	if e.Provider == "local" {
		var response struct {
			Embeddings [][]*float32 `json:"embeddings"`
			Input      *int         `json:"prompt_eval_count"`
		}
		if json.Unmarshal(data, &response) != nil {
			return nil, usage, e.embedError("invalid JSON", data)
		}
		if response.Input != nil {
			usage[0].Usage.Input, usage[0].Usage.Known.Input = *response.Input, true
		}
		return response.Embeddings, usage, nil
	}
	var response struct {
		Embeddings []struct {
			Values []*float32 `json:"values"`
		} `json:"embeddings"`
		Usage struct {
			Input *int `json:"promptTokenCount"`
		} `json:"usageMetadata"`
	}
	if json.Unmarshal(data, &response) != nil {
		return nil, usage, e.embedError("invalid JSON", data)
	}
	values := make([][]*float32, len(response.Embeddings))
	for i, embedding := range response.Embeddings {
		values[i] = embedding.Values
	}
	if response.Usage.Input != nil {
		usage[0].Usage.Input, usage[0].Usage.Known.Input = *response.Usage.Input, true
	}
	return values, usage, nil
}

func (e Embedder) embedRequest(texts []string, query bool) (string, []byte, error) {
	endpoint := e.URL
	var payload any
	if e.Provider == "local" {
		var err error
		endpoint, err = url.JoinPath(endpoint, "api/embed")
		if err != nil {
			return "", nil, fmt.Errorf("create embedding endpoint")
		}
		payload = struct {
			Model string   `json:"model"`
			Input []string `json:"input"`
		}{e.Model, texts}
	} else {
		endpoint = strings.TrimRight(endpoint, "/")
		if endpoint == "" {
			endpoint = "https://generativelanguage.googleapis.com/v1beta"
		}
		endpoint += "/models/" + url.PathEscape(e.Model) + ":batchEmbedContents"
		taskType := "RETRIEVAL_DOCUMENT"
		if query {
			taskType = "RETRIEVAL_QUERY"
		}
		requests := make([]any, len(texts))
		for i, text := range texts {
			requests[i] = map[string]any{"model": "models/" + e.Model, "taskType": taskType,
				"content": map[string]any{"parts": []map[string]string{{"text": text}}}}
		}
		payload = map[string]any{"requests": requests}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", nil, fmt.Errorf("encode embedding request")
	}
	return endpoint, body, nil
}

func (e Embedder) embedPost(ctx context.Context, endpoint string, body []byte, count int) ([]byte, []RequestUsage, error) {
	if int64(count) > (math.MaxInt64-64*1024-1)/(maxEmbeddingDimensions*24) {
		return nil, nil, fmt.Errorf("embedding response size overflow")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, nil, fmt.Errorf("create embedding request")
	}
	req.Header.Set("Content-Type", "application/json")
	if e.Provider == "gemini" && e.Key != "" {
		req.Header.Set("x-goog-api-key", e.Key)
	}
	client := e.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	isolated := *client
	isolated.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	usage := []RequestUsage{{Model: e.Model}}
	resp, err := isolated.Do(req)
	if err != nil {
		return nil, usage, fmt.Errorf("embedding request failed")
	}
	defer resp.Body.Close()
	// Bound the wire response, not just the decoded vectors.
	limit := int64(count)*maxEmbeddingDimensions*24 + 64*1024
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, usage, fmt.Errorf("read embedding response failed")
	}
	if int64(len(data)) > limit {
		return nil, usage, e.embedError("response too large", data)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, usage, e.embedError(fmt.Sprintf("HTTP %d", resp.StatusCode), data)
	}
	return data, usage, nil
}

func (e Embedder) embedError(reason string, data []byte) error {
	return fmt.Errorf("embedding: %w", (Judge{Key: e.Key}).responseError(reason, data))
}

func validateEmbeddings(values [][]*float32, count int, dimensions *int) ([][]float32, error) {
	if len(values) != count {
		return nil, fmt.Errorf("embedding vector count mismatch")
	}
	vectors := make([][]float32, len(values))
	for i, vector := range values {
		if len(vector) == 0 || len(vector) > maxEmbeddingDimensions {
			return nil, fmt.Errorf("embedding vector dimensions out of range")
		}
		if *dimensions == 0 {
			*dimensions = len(vector)
		}
		if len(vector) != *dimensions {
			return nil, fmt.Errorf("embedding vector dimensions mismatch")
		}
		vectors[i] = make([]float32, len(vector))
		for j, value := range vector {
			if value == nil || math.IsNaN(float64(*value)) || math.IsInf(float64(*value), 0) {
				return nil, fmt.Errorf("embedding vector contains nonfinite value")
			}
			vectors[i][j] = *value
		}
	}
	return vectors, nil
}
