package studio

import (
	"bytes"
	"encoding/json"
	"hash"
	"strings"
)

const MaxCodexFrameBytes = 256 << 10
const MaxCodexEvents = 8192

// CodexSSEParser accepts arbitrary byte fragments. Errors poison the parser;
// Finish never dispatches an unterminated frame. Transport owns deadlines/I/O.
type CodexSSEParser struct {
	pending                []byte
	frameCount             int
	total                  int
	started                bool
	failed                 bool
	failure                *CodexStreamFailure
	digest                 hash.Hash
	readBytes, digestBytes uint64
	decoder                codexDecodeState
	public                 codexPublicProjection
	sink                   RunLogPublicSink
	publicFailed           bool
}

func (p *CodexSSEParser) Start(r InvocationRequest, sink RunLogPublicSink) error {
	if p.started || p.total != 0 || p.failed {
		return ErrConflict
	}
	decoder, err := newCodexDecodeState(r)
	if err != nil {
		p.failed = true
		return p.failureAt("request_validation", nil, err)
	}
	p.started, p.decoder, p.public, p.sink = true, decoder, newCodexPublicProjection(r), sink
	return nil
}

func (p *CodexSSEParser) Feed(chunk []byte) error {
	if !p.started || p.failed {
		return ErrConflict
	}
	p.observeBytes(chunk)
	err := p.feed(chunk)
	if err != nil {
		p.failed = true
	}
	return err
}
func (p *CodexSSEParser) feed(chunk []byte) error {
	if len(chunk) > MaxCodexWireBytes-p.total {
		return p.failureAt("stream_limit", nil, ErrConflict)
	}
	p.total += len(chunk)
	p.pending = append(p.pending, chunk...)
	for {
		end, n := codexFrameEnd(p.pending)
		if end < 0 {
			if len(p.pending) > MaxCodexFrameBytes {
				return p.failureAt("frame_limit", nil, ErrConflict)
			}
			return nil
		}
		if end > MaxCodexFrameBytes || p.frameCount >= MaxCodexEvents {
			return p.failureAt("frame_limit", nil, ErrConflict)
		}
		data, err := parseCodexFrame(p.pending[:end])
		if err != nil {
			return p.failureAt("frame_parse", p.pending[:end], err)
		}
		if data != nil {
			before := len(p.decoder.out.Events)
			frame, phase, err := p.decoder.applyFrame(data)
			if err != nil {
				return p.failureAt(phase, data, err)
			}
			p.publishFrame(frame, p.decoder.out.Events[before:])
			p.frameCount++
		}
		p.pending = p.pending[end+n:]
	}
}

func (p *CodexSSEParser) publishFrame(frame codexEvent, events []InvocationEvent) {
	if p.publicFailed {
		return
	}
	observations, err := p.public.project(frame, events)
	if err == nil && len(observations) != 0 && p.sink != nil {
		err = p.sink(observations)
	}
	p.publicFailed = err != nil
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
		if line == "" || strings.HasPrefix(line, ":") {
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		// EventSource control metadata never authorizes reconnect or HTTP replay.
		if key == "id" || key == "retry" {
			continue
		}
		if !ok {
			return nil, codexProtocolFailure("sse_missing_colon", ErrConflict)
		}
		value = strings.TrimPrefix(value, " ")
		switch key {
		case "data":
			data = append(data, value)
		case "event":
			if event != "" {
				return nil, codexProtocolFailure("sse_duplicate_event", ErrConflict)
			}
			event = value
		default:
			return nil, codexProtocolFailure("sse_unsupported_field", ErrConflict)
		}
	}
	if len(data) == 0 {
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
		return nil, codexProtocolFailure("sse_invalid_json", err)
	}
	if event != "" && event != envelope.Type {
		return nil, codexProtocolFailure("sse_event_type_mismatch", ErrConflict)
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
func (p *CodexSSEParser) Finish() (CodexDecodedInvocation, error) {
	if p.failed || len(p.pending) != 0 {
		return p.diagnose(CodexDecodedInvocation{}, "unfinished_frame", ErrConflict, true)
	}
	result, err := p.decoder.finalize(p.frameCount)
	if err != nil {
		p.failed = true
	}
	return p.diagnose(result, "decode", err, true)
}
func DecodeCodexInvocation(r InvocationRequest, raw []byte) (CodexDecodedInvocation, error) {
	var p CodexSSEParser
	if err := p.Start(r, nil); err != nil {
		return p.diagnose(CodexDecodedInvocation{}, "request_validation", err, true)
	}
	if err := p.Feed(raw); err != nil {
		return p.diagnose(CodexDecodedInvocation{}, "decode", err, true)
	}
	return p.Finish()
}
