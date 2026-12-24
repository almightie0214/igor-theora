package conversation

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

// Excerpt is a part of a message: the place where words were found and what stands around it, or how the message starts.
type Excerpt struct {
	Conversation string `json:"conversation"`
	Event        int64  `json:"event"`
	Role         string `json:"role"`
	At           string `json:"at"`
	Before       string `json:"before"`
	Hit          string `json:"hit,omitempty"`
	After        string `json:"after,omitempty"`
}

// Said reads what was said in a conversation, the latest first. A reply is read from the transcript only when it is wanted.
func (e *Engine) Said(ctx context.Context, id string, want func(store.Said) bool) ([]store.Said, error) {
	list, err := e.Store.Said(id)
	if err != nil {
		return nil, err
	}
	list = slices.DeleteFunc(list, func(m store.Said) bool { return !want(m) })
	for i := range list {
		if err := e.readSaid(ctx, &list[i]); err != nil {
			return nil, err
		}
	}
	return list, nil
}

func (e *Engine) readSaid(ctx context.Context, m *store.Said) error {
	if m.Dir == "" {
		return ctx.Err()
	}
	item, err := session.ReadItemAt(ctx, filepath.Join(m.Dir, "transcript.jsonl"), m.Offset)
	m.Text, _ = splitNext(item.Text)
	return err
}

// Find looks for the words in what was said, the latest first, up to limit messages.
func (e *Engine) Find(ctx context.Context, id, query string, limit int) ([]Excerpt, error) {
	list, err := e.Store.Said(id)
	var found []Excerpt
	for i := 0; err == nil && i < len(list) && len(found) < limit; i++ {
		if err = e.readSaid(ctx, &list[i]); err == nil {
			if x := excerpt(id, list[i], query); x.Hit != "" {
				found = append(found, x)
			}
		}
	}
	return found, err
}

// Stars are the starred messages of a conversation, each at the words when it has them.
func (e *Engine) Stars(ctx context.Context, id, query string) ([]Excerpt, error) {
	list, err := e.Said(ctx, id, func(m store.Said) bool { return m.Star })
	stars := make([]Excerpt, len(list))
	for i, m := range list {
		stars[i] = excerpt(id, m, query)
	}
	return stars, err
}

// Matches counts how often the words stand in what was said before an event.
func (e *Engine) Matches(ctx context.Context, id, query string, before int64) (int, error) {
	list, err := e.Said(ctx, id, func(m store.Said) bool { return m.Event < before })
	n, query := 0, lower(oneLine(query))
	for _, m := range list {
		n += strings.Count(lower(oneLine(m.Text)), query)
	}
	return n, err
}

// Around reads the messages near one, from the person's word it answers on. Without an event it is the last reply.
func (e *Engine) Around(ctx context.Context, id string, event int64, query string) ([]Excerpt, error) {
	list, err := e.Store.Said(id)
	if err != nil || len(list) == 0 {
		return []Excerpt{}, err
	}
	const most = 8
	at := max(0, slices.IndexFunc(list, func(m store.Said) bool { return m.Event == event || event == 0 && m.Role == "assistant" }))
	from := at
	for from < len(list)-1 && from < at+most-1 && list[from].Role != "human" {
		from++
	}
	near := []Excerpt{}
	for i := from; i >= 0 && i > from-most; i-- {
		if err := e.readSaid(ctx, &list[i]); err != nil {
			return nil, err
		}
		words := ""
		if i == at {
			words = query
		}
		near = append(near, excerpt(id, list[i], words))
	}
	return near, nil
}

// unmarked takes off the marks that stand inside a line, for the screen shows a message without them.
var unmarked = strings.NewReplacer("**", "", "`", "")

func oneLine(s string) string { return strings.Join(strings.Fields(unmarked.Replace(s)), " ") }

// lower keeps the number of characters, so that a place in it is the same place in the original.
func lower(s string) string { return strings.Map(unicode.ToLower, s) }

// excerpt cuts the first place with the words out of a message, or its beginning when they are not there.
func excerpt(id string, m store.Said, query string) Excerpt {
	text := oneLine(m.Text)
	runes, query := []rune(text), lower(oneLine(query))
	x := Excerpt{Conversation: id, Event: m.Event, Role: m.Role, At: m.At}
	first := func(text string, most int) string {
		r := []rune(store.HideKeys(text))
		return string(r[:min(len(r), most)])
	}
	before, _, ok := strings.Cut(lower(text), query)
	if query == "" || !ok {
		x.Before = first(text, 400)
		return x
	}
	start := utf8.RuneCountInString(before)
	at, end := len(string(runes[:start])), len(string(runes[:start+utf8.RuneCountInString(query)]))
	for _, key := range store.Keys(text) { // Words found in a key stand for all of it.
		if key[0] < end && at < key[1] {
			at, end = min(at, key[0]), max(end, key[1])
		}
	}
	x.Hit, x.After = store.HideKeys(text[at:end]), first(text[end:], 110)
	around := []rune(store.HideKeys(text[:at]))
	x.Before = string(around[max(0, len(around)-24):])
	if len(around) > 24 {
		x.Before = "…" + x.Before
	}
	return x
}
