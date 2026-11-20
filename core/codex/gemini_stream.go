package codex

import (
	"bufio"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

type geminiPart struct {
	Text      string `json:"text"`
	Thought   bool   `json:"thought"`
	Signature string `json:"thoughtSignature"`
	Call      *struct {
		Name string          `json:"name"`
		Args json.RawMessage `json:"args"`
	} `json:"functionCall"`
}

type geminiChunk struct {
	Model      string `json:"modelVersion"`
	Candidates []struct {
		Content struct {
			Parts []geminiPart `json:"parts"`
		} `json:"content"`
		Finish string `json:"finishReason"`
	} `json:"candidates"`
	Usage *struct {
		Input    *int `json:"promptTokenCount"`
		Output   *int `json:"candidatesTokenCount"`
		Thoughts *int `json:"thoughtsTokenCount"`
		Cached   *int `json:"cachedContentTokenCount"`
	} `json:"usageMetadata"`
	Feedback struct {
		Block string `json:"blockReason"`
	} `json:"promptFeedback"`
	Error *struct {
		Code    json.RawMessage `json:"code"`
		Status  string          `json:"status"`
		Message string          `json:"message"`
	} `json:"error"`
}

// Gemini has no [DONE] frame: clean EOF after a finish reason completes the stream.
// Continue reading after that reason so a later usageMetadata frame is not lost.
func decodeGemini(r io.Reader, observer StreamObserver) (Response, error) {
	result := Response{}
	var text strings.Builder
	var calls []Item
	scan := bufio.NewScanner(r)
	scan.Buffer(make([]byte, 4096), 16<<20)
	var err error
	for scan.Scan() {
		line := scan.Text()
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		var chunk geminiChunk
		if json.Unmarshal([]byte(strings.TrimSpace(strings.TrimPrefix(line, "data:"))), &chunk) != nil {
			err = fmt.Errorf("invalid Gemini chunk JSON: %w", ErrProviderUnavailable)
			break
		}
		geminiMetadata(&result, chunk)
		if len(chunk.Candidates) > 0 {
			err = geminiParts(observer, chunk.Candidates[0].Content.Parts, &text, &calls)
		}
		if err != nil || chunk.Error != nil || chunk.Feedback.Block != "" {
			break
		}
	}
	if err == nil && scan.Err() != nil {
		err = fmt.Errorf("read Gemini stream: %v: %w", scan.Err(), ErrStreamBroken)
	}
	if err == nil && result.Status == "" {
		err = fmt.Errorf("Gemini stream ended without finish reason: %w", ErrStreamBroken)
	}
	if text.Len() > 0 {
		result.Items = append(result.Items, Item{Kind: "message", Role: "assistant", Text: text.String()})
	}
	result.Items = append(result.Items, calls...)
	return result, err
}

func geminiMetadata(result *Response, chunk geminiChunk) {
	result.recordServed(chunk.Model)
	if usage := chunk.Usage; usage != nil {
		var output *int
		if usage.Output != nil || usage.Thoughts != nil {
			total := 0
			if usage.Output != nil {
				total += *usage.Output
			}
			if usage.Thoughts != nil {
				total += *usage.Thoughts
			}
			output = &total
		}
		result.Usage.observe(usage.Input, output, usage.Cached)
	}
	if len(chunk.Candidates) > 0 {
		reason := chunk.Candidates[0].Finish
		switch reason {
		case "":
		case "STOP":
			result.Status = "completed"
		case "MAX_TOKENS":
			result.Status = "incomplete"
		default:
			result.Status, result.Error, result.ErrorCode = "failed", reason, reason
		}
	}
	if reason := chunk.Feedback.Block; reason != "" {
		result.Status, result.Error, result.ErrorCode = "failed", reason, reason
	}
	if chunk.Error != nil {
		code := chunk.Error.Status
		if code == "" {
			code = string(chunk.Error.Code)
			var quoted string
			if json.Unmarshal(chunk.Error.Code, &quoted) == nil {
				code = quoted
			}
		}
		result.Status, result.Error, result.ErrorCode = "failed", chunk.Error.Message, code
	}
}

func geminiParts(observer StreamObserver, parts []geminiPart, text *strings.Builder, calls *[]Item) error {
	for _, part := range parts {
		if part.Text != "" {
			event := StreamEvent{Op: "append", Kind: "text", Item: 1, Text: part.Text}
			if part.Thought {
				event.Kind, event.Item = "summary", 0
			} else {
				text.WriteString(part.Text)
			}
			if err := observe(observer, event); err != nil {
				return err
			}
		}
		if part.Call == nil {
			continue
		}
		id := make([]byte, 8)
		if _, err := rand.Read(id); err != nil {
			return fmt.Errorf("generate Gemini call id: %w", err)
		}
		call := Item{Kind: "function_call", CallID: fmt.Sprintf("theora-call-%x", id), Name: part.Call.Name, Arguments: string(part.Call.Args)}
		if call.Arguments == "" {
			call.Arguments = "{}"
		}
		index := 0
		for _, item := range *calls {
			if item.Kind == "function_call" {
				index++
			}
		}
		if part.Signature != "" {
			raw, _ := json.Marshal(geminiSignature{Type: "reasoning", Signature: part.Signature, CallID: call.CallID})
			*calls = append(*calls, Item{Kind: "reasoning", Raw: raw})
		}
		*calls = append(*calls, call)
		if err := observe(observer, StreamEvent{Op: "append", Kind: "arguments", Item: 2 + index,
			ItemID: call.CallID, CallID: call.CallID, Name: call.Name, Text: call.Arguments}); err != nil {
			return err
		}
	}
	return nil
}
