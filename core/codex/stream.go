package codex

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// DecodeStream consumes complete SSE frames; terminal failure and incomplete
// events are valid responses, while a truncated stream is unavailable.
func DecodeStream(r io.Reader) (Response, error) {
	scan := bufio.NewScanner(r)
	scan.Buffer(make([]byte, 4096), 16<<20)
	var result Response
	var event string
	var data []string
	for scan.Scan() {
		line := scan.Text()
		if line == "" {
			terminal, err := applyEvent(&result, event, strings.Join(data, "\n"))
			if err != nil || terminal {
				return result, err
			}
			event, data = "", nil
			continue
		}
		key, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch key {
		case "event":
			event = value
		case "data":
			data = append(data, value)
		}
	}
	return result, fmt.Errorf("stream ended without a terminal event: %w", ErrProviderUnavailable)
}

func applyEvent(result *Response, name, data string) (bool, error) {
	switch name {
	case "response.output_item.done", "response.completed", "response.failed", "response.incomplete":
	default:
		return false, nil
	}
	var event struct {
		Item     json.RawMessage `json:"item"`
		Response struct {
			Error struct{ Message string } `json:"error"`
			Usage struct {
				Input   int `json:"input_tokens"`
				Output  int `json:"output_tokens"`
				Details struct {
					Cached int `json:"cached_tokens"`
				} `json:"input_tokens_details"`
			} `json:"usage"`
		} `json:"response"`
	}
	if json.Unmarshal([]byte(data), &event) != nil {
		return false, fmt.Errorf("invalid stream event JSON: %w", ErrProviderUnavailable)
	}
	if name == "response.output_item.done" {
		var item Item
		if err := json.Unmarshal(event.Item, &item); err != nil {
			return false, fmt.Errorf("invalid output item: %w", ErrProviderUnavailable)
		}
		result.Items = append(result.Items, item)
		return false, nil
	}
	result.Status = strings.TrimPrefix(name, "response.")
	result.Error = event.Response.Error.Message
	result.Usage = Usage{event.Response.Usage.Input, event.Response.Usage.Output, event.Response.Usage.Details.Cached}
	return true, nil
}
