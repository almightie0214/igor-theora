package agent

import (
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
)

// designStream is owned by one main request; provider callbacks are synchronous.
// Only presentation notes leave it. It never adds model items or usage.
type designStream struct {
	loop             *loop
	request, attempt int
	lastItem         int
	target           codex.TargetAccount
	items            map[int]*designStreamItem
	order            []int
	reply            *designStreamItem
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
	if l.spec.Role != "designer" && l.spec.Role != "assistant" {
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
	kind := "commentary"
	switch event.Kind {
	case "text", "summary":
	case "arguments":
		if event.Name != "reply" {
			return nil
		}
		kind = "reply"
	default:
		return nil
	}
	item := s.items[event.Item]
	if item == nil {
		if kind == "reply" && s.reply != nil {
			return nil // only the first terminal candidate in this attempt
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
	if item.kind == "commentary" && item.capped {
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
	// Do not publish a split UTF-8 rune; retain its bytes until the next fragment.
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

// finish ends provisional items, not the reply. Validation and engine storage
// remain authoritative; a provider terminal event cannot confirm a preview.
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

// close retains ended commentary at request/run boundaries, unless invalid.
func (s *designStream) close(invalid bool) error {
	if s == nil {
		return nil
	}
	if err := s.flush(); err != nil {
		return err
	}
	for _, index := range s.order {
		item := s.items[index]
		if !invalid && item.ended && item.kind == "commentary" {
			continue
		}
		if err := s.reset(item); err != nil {
			return err
		}
	}
	return s.err
}
