package codex

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
)

var ErrStreamBroken = fmt.Errorf("stream broken: %w", ErrProviderUnavailable)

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

func applyEvent(result *Response, name, data string, stream Stream) (bool, error) {
	var reported struct {
		Response struct {
			ID    string
			Model string `json:"model"`
		} `json:"response"`
	}
	if json.Unmarshal([]byte(data), &reported) == nil {
		if reported.Response.ID != "" {
			result.ResponseID = reported.Response.ID
		}
		result.recordServed(reported.Response.Model)
	}
	name = eventName(name, data)
	switch name {
	case "response.function_call_arguments.delta":
		result.markOutput(false)
		return false, nil
	case "response.output_text.delta":
		result.markOutput(false)
		var part struct{ Delta string }
		if stream != nil && json.Unmarshal([]byte(data), &part) == nil {
			stream.Text(part.Delta)
		}
		return false, nil
	case "response.created", "response.queued", "response.in_progress", "response.output_item.done", "response.completed", "response.failed", "response.incomplete":
	default:
		return false, nil
	}
	var event struct {
		Item     json.RawMessage `json:"item"`
		Response struct {
			Error struct{ Code, Message string } `json:"error"`
			Usage struct {
				Input         *int `json:"input_tokens"`
				Output        *int `json:"output_tokens"`
				OutputDetails struct {
					Reasoning *int `json:"reasoning_tokens"`
				} `json:"output_tokens_details"`
				Details struct {
					Written *int `json:"cache_write_tokens"`
					Cached  *int `json:"cached_tokens"`
				} `json:"input_tokens_details"`
			} `json:"usage"`
		} `json:"response"`
	}
	if json.Unmarshal([]byte(data), &event) != nil {
		return false, fmt.Errorf("invalid stream event JSON: %w", ErrProviderUnavailable)
	}
	usage := event.Response.Usage
	if usage.OutputDetails.Reasoning != nil {
		result.ReasoningTokens = usage.OutputDetails.Reasoning
	}
	if usage.Details.Written != nil {
		result.Usage.CacheWrite = *usage.Details.Written
		result.Usage.Known.CacheWrite = true
	}
	result.Usage.observe(usage.Input, usage.Output, usage.Details.Cached)
	if name == "response.created" || name == "response.queued" || name == "response.in_progress" {
		return false, nil
	}
	if name == "response.output_item.done" {
		return false, result.appendOutput(event.Item)
	}
	result.Status = strings.TrimPrefix(name, "response.")
	result.Error = event.Response.Error.Message
	result.ErrorCode = event.Response.Error.Code
	return true, nil
}

func (r *Response) appendOutput(raw json.RawMessage) error {
	var item Item
	if err := json.Unmarshal(raw, &item); err != nil {
		return fmt.Errorf("invalid output item: %w", ErrProviderUnavailable)
	}
	if item.Kind == "function_call" || item.Kind == "message" {
		r.markOutput(item.Kind == "function_call")
	}
	r.Items = append(r.Items, item)
	return nil
}

func (r *Response) markOutput(tool bool) {
	if r.Timing.FirstOutput.IsZero() {
		r.Timing.FirstOutput = time.Now().UTC()
	}
	if tool && r.Timing.FirstTool.IsZero() {
		r.Timing.FirstTool = time.Now().UTC()
	}
}

func decodeResponses(r io.Reader, stream Stream) (Response, error) {
	var result Response
	err := Frames(r, func(name, data string) (bool, error) { return applyEvent(&result, name, data, stream) })
	return result, err
}

func eventName(name, data string) string {
	if name == "" {
		var envelope struct{ Type string }
		if json.Unmarshal([]byte(data), &envelope) == nil {
			return envelope.Type
		}
	}
	return name
}
