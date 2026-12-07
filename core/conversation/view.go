package conversation

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"path/filepath"
	"slices"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

type Item struct {
	ID         int64             `json:"id"`
	Kind       string            `json:"kind"`
	Text       string            `json:"text,omitempty"`
	Images     []string          `json:"images,omitempty"`
	Seq        int               `json:"seq,omitzero"`
	RecordedAt string            `json:"recorded_at"`
	Data       json.RawMessage   `json:"data,omitempty"`
	Task       string            `json:"task,omitempty"`
	MessageID  int64             `json:"message_id,omitzero"`
	Delivered  *string           `json:"delivered_at"`
	Withdrawn  bool              `json:"withdrawn,omitzero"`
	Count      int               `json:"count,omitzero"`
	Counts     map[string]int    `json:"counts,omitempty"`
	Calls      []json.RawMessage `json:"calls,omitempty"`
}
type View struct {
	store.Conversation
	Branch  string              `json:"branch"`
	Tasks   []store.TaskSummary `json:"tasks"`
	Items   []Item              `json:"items"`
	Pending *Pending            `json:"pending"`
	Stream  string              `json:"stream"`
	Todos   []store.Todo        `json:"todos"`
	// Waiting holds words the assistant has not received; they join Items when delivered.
	Waiting []store.HumanWord `json:"waiting"`
}

func (e *Engine) snapshot(c *store.Conversation) (*Pending, string) {
	e.mu.Lock()
	l := e.active[c.ID]
	e.mu.Unlock()
	if l == nil {
		if c.Status == "working" || c.Status == "permission" {
			c.Status = "idle"
		}
		return nil, ""
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.pending, l.stream.String()
}

type ListEntry struct {
	store.Conversation
	PermissionID      string `json:"permission_id,omitempty"`
	PermissionSummary string `json:"permission_summary,omitempty"`
}

func (e *Engine) List(project string) ([]ListEntry, error) {
	rows, err := e.Store.Conversations(project)
	if err != nil {
		return nil, err
	}
	list := make([]ListEntry, len(rows))
	for i, c := range rows {
		pending, _ := e.snapshot(&c)
		entry := ListEntry{Conversation: c}
		if pending != nil {
			entry.Status = "permission"
			entry.PermissionID = pending.ID
			target := pending.Target
			if pending.Spec != nil {
				target = pending.Spec.Outcome
			}
			entry.PermissionSummary = pending.Tool + " " + short(target)
		}
		list[i] = entry
	}
	return list, nil
}
func (e *Engine) Image(id, name string) (codex.Image, error) {
	c, err := e.Store.Conversation(id)
	if err != nil {
		return codex.Image{}, err
	}
	return readImage(c.Dir, name)
}
func (e *Engine) View(ctx context.Context, id string, before int64, limit int) (View, error) {
	var v View
	c, err := e.Store.Conversation(id)
	if err != nil {
		return v, err
	}
	v.Conversation = c
	v.Pending, v.Stream = e.snapshot(&v.Conversation)
	_, v.Branch, err = e.repository(ctx, c.Repo)
	if err != nil {
		return v, err
	}
	v.Tasks, err = e.Store.ConversationTasks(id)
	if err != nil {
		return v, err
	}
	v.Todos, err = e.Store.Todos(id)
	if err != nil {
		return v, err
	}
	v.Waiting, err = e.Store.PendingWords(id, true)
	if err != nil {
		return v, err
	}
	v.Items, err = e.page(ctx, c, before, limit)
	return v, err
}
func (e *Engine) page(ctx context.Context, c store.Conversation, before int64, limit int) ([]Item, error) {
	out := []Item{}
	for {
		batch := min(max(limit, 16), 200)
		rows, err := e.Store.ConversationEvents(c.ID, before, batch)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			before = row.ID
			if row.Role == "tool" && len(out) > 0 && out[len(out)-1].Kind == "tools" {
				if err := out[len(out)-1].addCall(row); err != nil {
					return nil, err
				}
				continue
			}
			if len(out) >= limit {
				return chronological(out), nil
			}
			item, err := e.item(ctx, c, row)
			if err != nil {
				return nil, err
			}
			out = append(out, item)
		}
		if len(rows) < batch {
			return chronological(out), nil
		}
	}
}
func chronological(items []Item) []Item {
	slices.Reverse(items)
	for i := range items {
		slices.Reverse(items[i].Calls)
	}
	return items
}
func (it *Item) addCall(row store.Event) error {
	var call struct{ Name string }
	if err := json.Unmarshal(row.Data, &call); err != nil {
		return err
	}
	it.ID = row.ID
	it.Count++
	it.Counts[call.Name]++
	it.Calls = append(it.Calls, row.Data)
	return nil
}
func (e *Engine) item(ctx context.Context, c store.Conversation, event store.Event) (Item, error) {
	it := Item{ID: event.ID, Kind: event.Role, RecordedAt: event.RecordedAt}
	if event.Kind == "permission" {
		it.Kind = "permission"
		it.Text = event.Summary
		it.Data = event.Data
		return it, nil
	}
	var data struct {
		Offset    int64
		Seq       int
		Task      string
		Text      string
		MessageID int64 `json:"message_id"`
	}
	if err := json.Unmarshal(event.Data, &data); err != nil {
		return it, err
	}
	switch event.Role {
	case "human":
		w, err := e.Store.HumanWord(c.ID, data.Seq)
		if err != nil {
			return it, err
		}
		it.Text, it.Seq = w.Body, w.Seq
		for _, name := range w.Images {
			it.Images = append(it.Images, "/api/conversations/"+c.ID+"/images/"+url.PathEscape(name))
		}
	case "assistant":
		msg, err := session.ReadItemAt(ctx, filepath.Join(c.Dir, "transcript.jsonl"), data.Offset)
		if err != nil {
			return it, err
		}
		it.Text = msg.Text
	case "tell":
		it.Task, it.MessageID = data.Task, data.MessageID
		at, err := e.Store.MessageDelivered(it.Task, it.MessageID)
		if errors.Is(err, sql.ErrNoRows) {
			it.Withdrawn = true
			return it, nil
		}
		if err != nil {
			return it, err
		}
		it.Delivered = at
	case "task":
		it.Task = data.Task
	case "notice":
		it.Text = data.Text
	case "tool":
		it.Kind = "tools"
		it.Counts = map[string]int{}
		err := it.addCall(event)
		return it, err
	default:
		it.Text = event.Summary
	}
	return it, nil
}
