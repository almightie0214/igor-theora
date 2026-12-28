package conversation

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

type Item struct {
	Grants     []GrantRequest  `json:"grants,omitempty"`
	ID         int64           `json:"id"`
	Kind       string          `json:"kind"`
	Text       string          `json:"text,omitempty"`
	Again      *Again          `json:"again,omitempty"` // when Text cannot be sent again as it is
	Next       []Next          `json:"next,omitempty"`
	Looking    string          `json:"looking,omitempty"`
	Images     []string        `json:"images,omitempty"`
	Files      []FileLink      `json:"files,omitempty"`
	Seq        int             `json:"seq,omitzero"`
	RecordedAt string          `json:"recorded_at"`
	Data       json.RawMessage `json:"data,omitempty"`
	Task       string          `json:"task,omitempty"`
	MessageID  int64           `json:"message_id,omitzero"`
	Delivered  *string         `json:"delivered_at"`
	Withdrawn  bool            `json:"withdrawn,omitzero"`
	Calls      []Step          `json:"calls,omitempty"`
	Spent      *Spent          `json:"spent,omitempty"`
	Compacted  *Sizes          `json:"compacted,omitempty"`
	Switched   *Switch         `json:"switched,omitempty"`
	Rewound    *GoneBack       `json:"rewound,omitempty"`
	Version    int             `json:"version,omitzero"` // of a plan
	Starred    bool            `json:"starred,omitzero"`
}

// FileLink names a file a person attached and where the console reads it.
type FileLink struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}
type View struct {
	store.Conversation
	Tasks []store.TaskSummary      `json:"tasks"`
	Items []Item                   `json:"items"`
	Words []store.HumanWordOutline `json:"words"`
	Progress
	Pending *Pending `json:"pending"`
	// Failure says why the conversation stopped, when its status is error.
	Failure json.RawMessage `json:"failure,omitempty"`
	// Context is how full the model is, left out when that is not known.
	Context *session.ContextSize `json:"context,omitempty"`
	// Rewind is the last time the person went back. The message box holds other words after that, and after it is undone.
	Rewind int64 `json:"rewind,omitzero"`
	// Origin is the conversation this one forked off. Forks are those that forked off answers of this one.
	Origin *store.Origin `json:"origin,omitempty"`
	Forks  []store.Fork  `json:"forks"`
	// Sides are its questions on the side.
	Sides []store.SideQuestion `json:"sides"`
	// Allowed counts what the person let this conversation do.
	Allowed int          `json:"allowed"`
	Stream  []StreamPart `json:"stream"`
	Todos   []store.Todo `json:"todos"`
	// Turns lists the turns that changed files, for the conversation's change view.
	Turns  []TurnStart `json:"turns"`
	Canvas CanvasState `json:"canvas"`
	// Waiting holds words not yet received that still have a choice of when they go.
	// Sent holds the rest, which the session takes as soon as it can. Both join Items when delivered.
	Waiting []WaitingWord `json:"waiting"`
	Sent    []Item        `json:"sent"`
	// Jobs are the background commands still running. Run is the console run their numbers are from.
	Jobs []Job  `json:"jobs"`
	Run  string `json:"run"`
	// Reviewing is the review of its changes that runs.
	Reviewing *Reviewing `json:"reviewing,omitempty"`
	// Pulling is a pull that waits for the assistant to merge first, or that failed after.
	Pulling *Pulling `json:"pulling,omitempty"`
	// Logins names the MCP servers that its session cannot call before the person logs in.
	Logins []Login `json:"logins,omitempty"`
}

// WaitingWord is a word as the screen shows it.
type WaitingWord struct {
	store.HumanWord
	Again *Again `json:"again,omitempty"` // as in Item
}

// held reports whether an undelivered word still has a choice of when it goes: during a
// turn, for the end of a turn the human stopped, while the person changes one before it, and when no session runs to take
// it, or until its time comes. A session that is preparing or waiting takes the rest at once, so they read as sent.
func (e *Engine) held(c store.Conversation) func(store.HumanWord) bool {
	e.mu.Lock()
	l := e.active[c.ID]
	e.mu.Unlock()
	if l == nil {
		return func(store.HumanWord) bool { return true }
	}
	l.mu.Lock()
	stopped := l.stopped
	l.mu.Unlock()
	turn := c.Status == "working" || c.Status == "asking"
	e.rewording.Lock()
	first := e.rewording.first(c.ID)
	e.rewording.Unlock()
	return func(w store.HumanWord) bool {
		return turn || w.At != "" || w.Delivery == "later" && (stopped || first != 0 && w.Seq >= first)
	}
}

// Reserve ends the session of a conversation at rest, which starts none before finish. It gives nil for one at work.
// Task notices bypass the HTTP item lock. Defer their wake, not the watcher
// which also delivers events for unrelated conversations.
func (e *Engine) Reserve(id string, automatic bool) (finish func() error) {
	e.mu.Lock()
	if _, busy := e.halted[id]; busy {
		e.mu.Unlock()
		return nil
	}
	if automatic && e.Reviewing(id) != nil {
		e.mu.Unlock()
		return nil
	}
	l := e.active[id]
	if l != nil {
		l.mu.Lock()
		if automatic || !l.idle || l.pending != nil {
			l.mu.Unlock()
			e.mu.Unlock()
			return nil
		}
		l.cancel(errSessionEnd)
		l.mu.Unlock()
	}
	e.halted[id] = false
	delete(e.packing, id)
	e.mu.Unlock()
	e.StopReview(id)
	if l != nil {
		<-l.done
	}
	if err := e.releaseRepos(id); err != nil {
		// cleanupResult retains the error and actions in the live console.
		e.Report(lang.Textf("보관 중 저장소 쓰기 권한 회수 실패"), err)
	}
	return func() error { return e.goOn(id) }
}

// goOn lets a conversation start sessions again, and the one that was to start meanwhile.
func (e *Engine) goOn(id string) error {
	e.mu.Lock()
	pending := e.halted[id]
	delete(e.halted, id)
	e.mu.Unlock()
	e.wind()
	if pending && e.ctx.Err() == nil {
		// Wake re-reads the live row. A failed archive must not lose
		// a notice already consumed by the watcher's cursor.
		return e.Wake(id)
	}
	return nil
}

func (e *Engine) snapshot(c *store.Conversation) (*Pending, []StreamPart, Progress) {
	c.Playground = config.IsPlayground(e.Profile, c.Project)
	e.mu.Lock()
	l := e.active[c.ID]
	e.mu.Unlock()
	if l == nil {
		return nil, []StreamPart{}, Progress{}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	c.SandboxPending = l.pending == nil && l.exec != nil && l.exec.starting != nil
	pending := l.pending
	if pending != nil && len(pending.Tasks) > 0 {
		// Approval replaces the controls on the live specifications. Readers
		// keep independent structs and the immutable values from this instant.
		pending = new(*pending)
		pending.Tasks = slices.Clone(pending.Tasks)
		for i, r := range pending.Tasks {
			r.Spec = new(*r.Spec)
			r.Spec.Controls = slices.Clone(r.Spec.Controls)
			pending.Tasks[i] = r
		}
	}
	now := l.progress
	now.Tokens = l.turn.NewInput + l.turn.Output
	if now.Command != nil {
		now.Command = new(*now.Command)
	}
	return pending, append([]StreamPart{}, l.stream...), now
}

type ListEntry struct {
	store.Conversation
	Attention Attention `json:"attention"`
}

func (e *Engine) List() ([]ListEntry, error) {
	rows, err := e.Store.Conversations()
	if err != nil {
		return nil, err
	}
	list, attention := make([]ListEntry, len(rows)), e.Attentions()
	for i, c := range rows {
		e.snapshot(&c)
		list[i] = ListEntry{c, attention[c.ID]}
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

// AttachedFile returns a file a person attached, as it is kept, and the type a browser shows it as.
func (e *Engine) AttachedFile(id, name string) (mime string, data []byte, err error) {
	c, err := e.Store.Conversation(id)
	if err != nil {
		return "", nil, err
	}
	data, err = readAttached(filepath.Join(c.Dir, fileFolder), name)
	return storedMime(name), data, err
}
func (e *Engine) View(ctx context.Context, id string, before int64, limit int) (View, error) {
	var v View
	c, err := e.Store.Conversation(id)
	if err != nil {
		return v, err
	}
	v.Conversation = c
	v.Pending, v.Stream, v.Progress = e.snapshot(&v.Conversation)
	if c.Status == "error" {
		if v.Failure, err = e.Store.ConversationFailure(id); err != nil {
			return v, err
		}
	}
	if v.Context, err = e.Context(id); err != nil {
		return v, err
	}
	if v.Rewind, err = e.Store.LastRewind(id); err != nil {
		return v, err
	}
	if err := e.related(&v); err != nil {
		return v, err
	}
	v.Tasks, err = e.Store.ConversationTasks(id)
	if err != nil {
		return v, err
	}
	allowed, _ := e.Allowed(id) // Rules that cannot be read say so where they are listed, not over the conversation.
	v.Allowed = len(allowed)
	v.Jobs, v.Run = slices.DeleteFunc(e.Background(id), func(j Job) bool { return !j.EndedAt.IsZero() }), e.TerminalRun()
	v.Reviewing, v.Pulling, v.Logins = e.Reviewing(id), e.Pulling(id), e.logins(id)
	v.Todos, err = e.Store.Todos(id)
	if err != nil {
		return v, err
	}
	if v.Words, err = e.Store.ConversationWords(id); err != nil {
		return v, err
	}
	for i := range v.Words {
		text, _ := e.shown(v.Words[i].Body, v.Words[i].Comments)
		v.Words[i].Summary = cmp.Or(store.Line(ownLine(text), 120), attachedOnly(e.language(), v.Words[i]))
	}
	if v.Turns, err = turnStarts(c.Dir, v.Words); err != nil {
		return v, err
	}
	if v.Canvas, err = canvasState(c.Dir); err != nil {
		return v, err
	}
	if v.Waiting, v.Sent, err = e.unheard(v.Conversation); err != nil {
		return v, err
	}
	v.Items, err = e.page(ctx, c, before, limit)
	return v, err
}

func (e *Engine) related(v *View) (err error) {
	if v.Origin, v.Forks, err = e.Store.Related(v.ID); err == nil {
		v.Sides, err = e.Store.SideQuestions(v.ID)
	}
	return err
}

// unheard lists the words that the assistant has not received: those that can still go at another time, and the others.
func (e *Engine) unheard(c store.Conversation) (waiting []WaitingWord, sent []Item, err error) {
	words, err := e.Store.PendingWords(c.ID)
	held := e.held(c)
	waiting, sent = []WaitingWord{}, []Item{}
	for _, w := range words {
		if held(w) {
			var again *Again
			w.Body, again = e.shown(w.Body, w.Comments)
			waiting = append(waiting, WaitingWord{w, again})
		} else {
			sent = append(sent, e.humanItem(c.ID, w, Item{Kind: "human", RecordedAt: w.RecordedAt}))
		}
	}
	return waiting, sent, err
}
func (e *Engine) page(ctx context.Context, c store.Conversation, before int64, limit int) ([]Item, error) {
	out := []Item{}
	stars, err := e.Store.Stars(c.ID)
	if err != nil {
		return nil, err
	}
	for {
		batch := min(max(limit, 16), 200)
		rows, err := e.Store.ConversationEvents(c.ID, before, batch)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			before = row.ID
			if len(out) >= limit && !joins(out, row) {
				return chronological(out), nil
			}
			if out, err = e.addRow(ctx, c, out, row); err != nil {
				return nil, err
			}
			out[len(out)-1].Starred = slices.Contains(stars, out[len(out)-1].ID)
		}
		if len(rows) < batch {
			return chronological(out), nil
		}
	}
}

// joins tells that a row belongs to the last item: tool calls that follow each other are one.
func joins(items []Item, row store.Event) bool {
	return row.Role == "tool" && len(items) > 0 && items[len(items)-1].Kind == "tools"
}

func (e *Engine) addRow(ctx context.Context, c store.Conversation, items []Item, row store.Event) ([]Item, error) {
	if joins(items, row) {
		return items, items[len(items)-1].addCall(row)
	}
	item, err := e.item(ctx, c, row)
	return append(items, item), err
}

func chronological(items []Item) []Item {
	slices.Reverse(items)
	for i := range items {
		slices.Reverse(items[i].Calls)
	}
	return items
}

// CanvasState is the canvas as the conversation view shows it: how many frames, and the
// board's revision, which changes whenever a frame is put or removed.
type CanvasState struct {
	Frames int `json:"frames"`
	Rev    int `json:"rev"`
}

// Visual is a show_visual drawing: its event id, title and markup.
type Visual struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
	HTML  string `json:"html,omitempty"`
}

// addCall adds a tool call to its item, with the id its input and output are read by.
func (it *Item) addCall(row store.Event) error {
	step := Step{ID: row.ID}
	if err := json.Unmarshal(row.Data, &step); err != nil {
		return err
	}
	it.ID, step.Text = row.ID, ""
	it.Calls = append(it.Calls, step)
	return nil
}

func (e *Engine) item(ctx context.Context, c store.Conversation, event store.Event) (Item, error) {
	it := Item{ID: event.ID, Kind: event.Role, RecordedAt: event.RecordedAt}
	if event.Kind != "turn" {
		return e.asked(c.ID, event, it)
	}
	var data struct {
		Offset    int64
		Seq       int
		Task      string
		Text      string
		Shown     string
		Grants    []string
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
		return e.humanItem(c.ID, w, it), nil
	case "assistant":
		msg, err := session.ReadItemAt(ctx, filepath.Join(c.Dir, "transcript.jsonl"), data.Offset)
		if err != nil {
			return it, err
		}
		it.Text, it.Next = splitNext(msg.Text)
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
	case "done", "compact", "switch", "rewind", "fresh":
		err := e.line(c.ID, event, &it)
		return it, err
	case "notice":
		it.Text = cmp.Or(data.Shown, data.Text)
		it.Grants = e.access.active(data.Grants)
	case "tool":
		it.Kind = "tools"
		err := it.addCall(event)
		for i := range it.Calls {
			it.Calls[i].Kept = e.remembers(c, it.Calls[i])
		}
		return it, err
	default:
		it.Text = event.Summary
	}
	return it, nil
}

// TaskDetail is a Task as the console shows it, with the words that it rests on in the person's language.
func (e *Engine) TaskDetail(ctx context.Context, id string) (store.ConsoleDetail, error) {
	d, err := e.Store.ConsoleDetail(ctx, id)
	if err == nil && d.Origin != nil {
		for i, w := range d.Origin.Words {
			d.Origin.Words[i].Body, _ = e.shown(w.Body, w.Comments)
		}
	}
	return d, err
}

// ownLine is the first line that is not a quote, or the first line of words that only quote.
func ownLine(text string) string {
	first := ""
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, ">") {
			return line
		}
		if first == "" {
			first = line
		}
	}
	return first
}

// attachedOnly stands for the words of a message that has none.
func attachedOnly(l lang.Language, w store.HumanWordOutline) string {
	var parts []string
	if w.Images > 0 {
		parts = append(parts, l.Say("이미지 %d개", w.Images))
	}
	if w.Files > 0 {
		parts = append(parts, l.Say("파일 %d개", w.Files))
	}
	return strings.Join(parts, " · ")
}

func (e *Engine) humanItem(conversation string, w store.HumanWord, it Item) Item {
	it.Text, it.Again = e.shown(w.Body, w.Comments)
	it.Looking, it.Seq = w.Looking, w.Seq
	for _, name := range w.Images {
		it.Images = append(it.Images, "/api/conversations/"+conversation+"/images/"+url.PathEscape(name))
	}
	for _, f := range w.Files {
		it.Files = append(it.Files, FileLink{Name: f.Name, URL: "/api/conversations/" + conversation + "/files/" + url.PathEscape(f.Stored)})
	}
	return it
}
