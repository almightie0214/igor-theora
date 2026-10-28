package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

func observe(observer StreamObserver, event StreamEvent) error {
	if observer == nil {
		return nil
	}
	if err := observer(event); err != nil {
		if observerFailed(err) {
			return err
		}
		return &ErrStreamObserver{Cause: err}
	}
	return nil
}

func observerFailed(err error) bool {
	var delivery *ErrStreamObserver
	return errors.As(err, &delivery)
}

func (c *Client) streamObserver(req Request) StreamObserver {
	if req.Observer == nil {
		return nil
	}
	target := TargetAccount{Provider: c.auth.Provider, Model: req.Model, Account: c.auth.credentials().account}
	if target.Provider == "" {
		target.Provider = "codex"
	}
	return func(event StreamEvent) error {
		event.Target = target
		return observe(req.Observer, event)
	}
}

// A rejected HTTP attempt still starts; token refresh is not a stream.
func (c *Client) sendAttempt(ctx context.Context, req Request, body []byte) (*http.Response, authValues, error) {
	if ctx.Err() != nil {
		return nil, authValues{}, ctx.Err()
	}
	if err := observe(req.Observer, StreamEvent{Op: "begin"}); err != nil {
		return nil, authValues{}, err
	}
	resp, sent, err := c.send(ctx, req.cacheID(), body)
	if err != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if delivery := observe(req.Observer, StreamEvent{Op: "invalidate"}); delivery != nil {
			closeResponse(resp)
			return nil, sent, delivery
		}
	}
	return resp, sent, err
}

func (c *Client) readAttempt(ctx context.Context, req Request, resp *http.Response, secrets []string) (Response, error) {
	result, err := c.readResponse(ctx, resp, secrets, req.Observer)
	if observerFailed(err) {
		return Response{}, err
	}
	if err != nil || result.Status != "completed" {
		if delivery := invalidateStream(req, resp); delivery != nil {
			return Response{}, delivery
		}
	}
	return result, err
}

// Non-2xx attempts were invalidated before their bodies were read.
func invalidateStream(req Request, resp *http.Response) error {
	if resp != nil && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return observe(req.Observer, StreamEvent{Op: "invalidate"})
	}
	return nil
}

func decodeProgress(r io.Reader, observer StreamObserver) (Response, error) {
	result := Response{Usage: Usage{Known: &UsageKnown{}}}
	items := make(map[int]StreamEvent)
	err := Frames(r, func(name, data string) (bool, error) {
		name = eventName(name, data)
		if observer != nil {
			if err := progressEvent(observer, items, name, data); err != nil {
				return false, err
			}
		}
		return applyEvent(&result, name, data)
	})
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

func progressEvent(observer StreamObserver, items map[int]StreamEvent, name, data string) error {
	switch name {
	case "response.output_item.added", "response.output_text.delta", "response.function_call_arguments.delta", "response.reasoning_summary_text.delta":
	default:
		return nil
	}
	var event struct {
		Index   int    `json:"output_index"`
		Part    int    `json:"content_index"`
		Summary int    `json:"summary_index"`
		ID      string `json:"item_id"`
		Delta   string `json:"delta"`
		Item    struct {
			ID, Type, Name string
			CallID         string `json:"call_id"`
		} `json:"item"`
	}
	if json.Unmarshal([]byte(data), &event) != nil {
		return fmt.Errorf("invalid stream progress JSON: %w", ErrProviderUnavailable)
	}
	if name == "response.output_item.added" {
		items[event.Index] = StreamEvent{ItemID: event.Item.ID, CallID: event.Item.CallID, Name: event.Item.Name}
		return nil
	}
	fragment := items[event.Index]
	fragment.Op, fragment.Item, fragment.Part, fragment.Text = "append", event.Index, event.Part, event.Delta
	if event.ID != "" {
		fragment.ItemID = event.ID
	}
	fragment.Kind = "text"
	if name == "response.function_call_arguments.delta" {
		fragment.Kind = "arguments"
	} else if name == "response.reasoning_summary_text.delta" {
		fragment.Kind, fragment.Part = "summary", event.Summary
	}
	return observe(observer, fragment)
}
