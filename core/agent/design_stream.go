package agent

import (
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
)

func (l *loop) cliContext() *codex.CLIContext {
	dir := l.spec.CLIDir
	if dir == "" {
		dir = l.spec.TempDir
		if l.hasTool("write_file") {
			dir = l.spec.Worktree
			if l.spec.Assistant != nil {
				dir = l.spec.Assistant.ProjectDir
			}
		}
	}
	paths := map[string]string{"{tmp}": l.spec.TempDir, "{assets}": l.spec.AssetRoot}
	if l.spec.AssetHome != "" {
		paths["{tools}"] = filepath.Join(l.spec.AssetHome, "tools")
	}
	return &codex.CLIContext{Dir: dir, Paths: paths, IdleTimeout: l.spec.RunIdleTimeout, Tool: l.cliTool}
}

func (l *loop) cliTool(event codex.StreamEvent) error {
	switch event.Op {
	case "tool_call":
		if err := l.emit(ToolCall, map[string]string{"type": "cli_tool_call", "call_id": event.CallID, "name": event.Name, "arguments": event.Text}); err != nil {
			return err
		}
		if l.spec.Assistant != nil {
			return l.taint(codex.Item{CallID: event.CallID, Name: event.Name})
		}
	case "tool_result":
		return l.emit(ToolResult, map[string]string{"type": "cli_tool_output", "call_id": event.CallID,
			"output": clipOutput(strings.ToValidUTF8(event.Text, "\uFFFD"), 64<<10)})
	}
	return nil
}

// Provider callbacks are synchronous, so one request needs no stream locking.
type designStream struct {
	loop             *loop
	request, attempt int
	lastItem         int
	target           codex.TargetAccount
	items            map[int]*designStreamItem
	order            []int
	reply            *designStreamItem
	otherCall        bool
	err              error
}

type designStreamItem struct {
	index, part                   int
	kind, raw, text               string
	sent                          int
	begun, invalid, capped, ended bool
	last                          time.Time
}

type designStreamNote struct {
	Request  int    `json:"request"`
	Attempt  int    `json:"attempt"`
	Item     int    `json:"item"`
	Kind     string `json:"kind"`
	Op       string `json:"op"`
	Text     string `json:"text"`
	Provider string `json:"provider,omitempty"`
	Model    string `json:"model,omitempty"`
}

func (l *loop) designObserver(req *codex.Request) error {
	if l.spec.Role != "designer" {
		return nil
	}
	if err := l.stream.close(false); err != nil {
		return err
	}
	l.designRequests++
	l.stream = &designStream{loop: l, request: l.designRequests}
	req.Observer = l.stream.observe
	return nil
}

func (s *designStream) note(item *designStreamItem, op, text string) error {
	if s.err != nil {
		return s.err
	}
	n := designStreamNote{Request: s.request, Attempt: s.attempt, Item: item.index, Kind: item.kind, Op: op, Text: text}
	if op == "begin" {
		n.Provider, n.Model = s.target.Provider, s.target.Model
	}
	s.err = s.loop.emit(Note, map[string]any{"design_stream": n})
	return s.err
}

func (s *designStream) observe(event codex.StreamEvent) error {
	if s.err != nil {
		return s.err
	}
	switch event.Op {
	case "begin":
		if err := s.close(true); err != nil {
			return err
		}
		s.attempt++
		s.otherCall = false
		s.target = event.Target
		s.items, s.order, s.reply = make(map[int]*designStreamItem), nil, nil
	case "invalidate":
		return s.close(true)
	case "append":
		return s.append(event)
	}
	return nil
}

func (s *designStream) append(event codex.StreamEvent) error {
	if s.items == nil {
		return nil // no transport begin, no attributable preview
	}
	if len(s.order) > 0 && event.Item != s.lastItem {
		if err := s.flush(); err != nil {
			return err
		}
	}
	s.lastItem = event.Item
	kind := s.previewKind(event)
	if kind == "" {
		return nil
	}
	item := s.items[event.Item]
	if item == nil {
		if kind == "reply" && s.reply != nil {
			return nil
		}
		item = &designStreamItem{index: event.Item, part: event.Part, kind: kind}
		s.items[event.Item] = item
		s.order = append(s.order, event.Item)
		if kind == "reply" {
			s.reply = item
		}
	}
	if item.invalid || item.ended || item.kind != kind {
		return nil
	}
	return s.publish(item, event)
}

func (s *designStream) previewKind(event codex.StreamEvent) string {
	switch event.Kind {
	case "text":
		return "say" // written for the person; the console shows it outside the work record
	case "summary":
		return "commentary"
	case "arguments":
		if event.Name != "reply" {
			s.otherCall = true
		} else if !s.otherCall {
			return "reply"
		}
	}
	return ""
}

func (s *designStream) publish(item *designStreamItem, event codex.StreamEvent) error {
	text, ok, capped := item.preview(event)
	if !ok {
		return s.reset(item)
	}
	item.text = text
	if !item.begun && text != "" {
		item.begun = true
		if err := s.note(item, "begin", ""); err != nil {
			return err
		}
	}
	if item.begun && (item.sent == 0 || len(text)-item.sent >= 4096 || s.loop.spec.Clock.Now().Sub(item.last) >= 100*time.Millisecond || capped) {
		if err := s.flushItem(item); err != nil {
			return err
		}
	}
	if capped && !item.capped {
		item.capped = true
		return s.note(item, "truncated", "")
	}
	return nil
}

func (item *designStreamItem) preview(event codex.StreamEvent) (string, bool, bool) {
	if item.kind != "reply" && item.capped {
		return item.text, true, true
	}
	if event.Kind == "summary" && item.part != event.Part {
		item.part = event.Part
		if item.raw != "" {
			event.Text = "\n\n" + event.Text
		}
	}
	item.raw += event.Text
	if item.kind == "reply" {
		p := readReplyPrefix(item.raw)
		return p.text, !p.bad, p.capped
	}
	text := item.raw
	// Provider fragments may split a UTF-8 rune.
	for len(text) > 0 && !utf8.ValidString(text) && len(item.raw)-len(text) < utf8.UTFMax {
		text = text[:len(text)-1]
	}
	if !utf8.ValidString(text) {
		return "", false, false
	}
	capped := len(text) > replyPrefixLimit
	if capped {
		text = text[:replyPrefixLimit]
		for !utf8.ValidString(text) {
			text = text[:len(text)-1]
		}
		item.raw = ""
	}
	return text, true, capped
}

func (s *designStream) flushItem(item *designStreamItem) error {
	if !item.begun || item.invalid || item.sent == len(item.text) {
		return nil
	}
	if err := s.note(item, "append", item.text[item.sent:]); err != nil {
		return err
	}
	item.sent, item.last = len(item.text), s.loop.spec.Clock.Now()
	return nil
}

func (s *designStream) flush() error {
	for _, index := range s.order {
		if err := s.flushItem(s.items[index]); err != nil {
			return err
		}
	}
	return s.err
}

func (s *designStream) reset(item *designStreamItem) error {
	item.invalid = true
	item.raw, item.text = "", ""
	if item.begun {
		item.begun = false
		return s.note(item, "reset", "")
	}
	return s.err
}

// A provider terminal event cannot confirm a preview; validation and storage remain authoritative.
func (s *designStream) finish(invalid bool) error {
	if s == nil {
		return nil
	}
	if invalid {
		return s.close(true)
	}
	if err := s.flush(); err != nil {
		return err
	}
	for _, index := range s.order {
		item := s.items[index]
		if item.begun && !item.ended {
			item.ended = true
			if err := s.note(item, "end", ""); err != nil {
				return err
			}
		}
	}
	return s.err
}

func (s *designStream) close(invalid bool) error {
	if s == nil {
		return nil
	}
	if err := s.flush(); err != nil {
		return err
	}
	for _, index := range s.order {
		item := s.items[index]
		if !invalid && item.ended && item.kind != "reply" {
			continue
		}
		if err := s.reset(item); err != nil {
			return err
		}
	}
	return s.err
}
