package studio

import (
	"bytes"
	"encoding/json"
	"strings"
)

const MaxCodexFrameBytes = 256 << 10
const MaxCodexEvents = 8192

// CodexSSEParser accepts arbitrary byte fragments. Errors poison the parser;
// Finish never dispatches an unterminated frame. Transport owns deadlines/I/O.
type CodexSSEParser struct {
	pending []byte
	frames  []json.RawMessage
	total   int
	failed  bool
}

func (p *CodexSSEParser) Feed(chunk []byte) error {
	if p.failed {
		return ErrConflict
	}
	err := p.feed(chunk)
	if err != nil {
		p.failed = true
	}
	return err
}
func (p *CodexSSEParser) feed(chunk []byte) error {
	if len(chunk) > MaxCodexWireBytes-p.total {
		return ErrConflict
	}
	p.total += len(chunk)
	p.pending = append(p.pending, chunk...)
	for {
		end, n := codexFrameEnd(p.pending)
		if end < 0 {
			if len(p.pending) > MaxCodexFrameBytes {
				return ErrConflict
			}
			return nil
		}
		if end > MaxCodexFrameBytes || len(p.frames) >= MaxCodexEvents {
			return ErrConflict
		}
		data, err := parseCodexFrame(p.pending[:end])
		if err != nil {
			return err
		}
		if data != nil {
			p.frames = append(p.frames, data)
		}
		p.pending = p.pending[end+n:]
	}
}
func codexFrameEnd(b []byte) (int, int) {
	a, c := bytes.Index(b, []byte("\n\n")), bytes.Index(b, []byte("\r\n\r\n"))
	if c >= 0 && (a < 0 || c < a) {
		return c, 4
	}
	return a, 2
}
func parseCodexFrame(raw []byte) (json.RawMessage, error) {
	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	data := []string{}
	event := ""
	for _, line := range lines {
		if strings.HasPrefix(line, ":") {
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			return nil, ErrConflict
		}
		value = strings.TrimPrefix(value, " ")
		switch key {
		case "data":
			data = append(data, value)
		case "event":
			if event != "" {
				return nil, ErrConflict
			}
			event = value
		default:
			return nil, ErrConflict
		}
	}
	if len(data) == 0 {
		if event != "" {
			return nil, ErrConflict
		}
		return nil, nil
	}
	body := []byte(strings.Join(data, "\n"))
	if string(body) == "[DONE]" {
		return body, nil
	}
	var envelope struct {
		Type string `json:"type"`
	}
	if err := decodeCodexJSON(body, &envelope); err != nil {
		return nil, err
	}
	if event != "" && event != envelope.Type {
		return nil, ErrConflict
	}
	return body, nil
}
func decodeCodexJSON(raw []byte, v any) error {
	if _, err := canonicalJSONObject(raw); err != nil {
		return ErrConflict
	}
	if json.Unmarshal(raw, v) != nil {
		return ErrConflict
	}
	return nil
}
func (p *CodexSSEParser) Finish(r InvocationRequest) (CodexDecodedInvocation, error) {
	if p.failed || len(p.pending) != 0 {
		return CodexDecodedInvocation{}, ErrConflict
	}
	result, err := decodeCodexFrames(r, p.frames)
	if err != nil {
		p.failed = true
	}
	return result, err
}
func DecodeCodexInvocation(r InvocationRequest, raw []byte) (CodexDecodedInvocation, error) {
	var p CodexSSEParser
	if err := p.Feed(raw); err != nil {
		return CodexDecodedInvocation{}, err
	}
	return p.Finish(r)
}
