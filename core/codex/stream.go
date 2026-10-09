package codex

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// ErrStreamBroken identifies a stream interrupted before its terminal event.
var ErrStreamBroken = fmt.Errorf("stream broken: %w", ErrProviderUnavailable)

// DecodeStream consumes complete SSE frames; terminal failure and incomplete
// events are valid responses, while a truncated stream is unavailable.
func DecodeStream(r io.Reader) (Response, error) {
	var result Response
	err := Frames(r, func(event, data string) (bool, error) {
		return applyEvent(&result, event, data)
	})
	return result, err
}

// Frames dispatches SSE event/data frames until fn reports a terminal event.
// An EOF or read failure before a terminal event is ErrStreamBroken.
func Frames(r io.Reader, fn func(event, data string) (terminal bool, err error)) error {
	scan := bufio.NewScanner(r)
	scan.Buffer(make([]byte, 4096), 16<<20)
	var event string
	var data []string
	for scan.Scan() {
		line := scan.Text()
		if line == "" {
			if len(data) > 0 {
				terminal, err := fn(event, strings.Join(data, "\n"))
				if err != nil || terminal {
					return err
				}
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
	if scan.Err() != nil {
		return fmt.Errorf("read stream frame: %v: %w", scan.Err(), ErrStreamBroken)
	}
	return fmt.Errorf("stream ended without a terminal event: %w", ErrStreamBroken)
}

func applyEvent(result *Response, name, data string) (bool, error) {
	if name == "" {
		var envelope struct{ Type string }
		if json.Unmarshal([]byte(data), &envelope) == nil {
			name = envelope.Type
		}
	}
	switch name {
	case "response.output_item.done", "response.completed", "response.failed", "response.incomplete":
	default:
		return false, nil
	}
	var event struct {
		Item     json.RawMessage `json:"item"`
		Response struct {
			Error struct{ Code, Message string } `json:"error"`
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
	result.ErrorCode = event.Response.Error.Code
	result.Usage = Usage{event.Response.Usage.Input, event.Response.Usage.Output, event.Response.Usage.Details.Cached}
	return true, nil
}
