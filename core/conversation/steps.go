package conversation

import (
	"cmp"
	"context"
	"encoding/json"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/judge"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/linediff"
	"github.com/almightie0214/igor-theora/core/session"
)

// Step is one tool call as the conversation keeps and shows it, or one stretch of thinking. What went into a
// call and came out stays in the transcript, at Call and Output.
type Step struct {
	ID     int64  `json:"id,omitzero"` // the event's id, given when it is read
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Target string `json:"target"`
	// Status is empty for a call that did its work, blocked for one that was not allowed, stopped for one that never
	// ended, taken for one that a person ended by taking the browser over, running for one of a Task that has not ended yet and
	// failed for the rest. A command that ran has its exit code instead.
	Status string      `json:"status,omitempty"`
	Start  time.Time   `json:"start,omitzero"`
	End    time.Time   `json:"end,omitzero"`
	Exit   *int        `json:"exit_code,omitempty"`
	Job    uint64      `json:"job,omitzero"` // the number of a command left running
	First  int         `json:"first_line,omitzero"`
	Last   int         `json:"last_line,omitzero"`
	Found  *int        `json:"found,omitempty"`
	More   bool        `json:"more,omitzero"` // there were more matches than the output holds
	Change *stepChange `json:"change,omitempty"`
	Model  string      `json:"model,omitempty"` // the model that read the web, or that the work was handed to
	// Work is the number of the work that the call handed to another model, or that it is a call of.
	Work    int           `json:"work,omitzero"`
	Pages   []string      `json:"pages,omitempty"`
	Visual  string        `json:"visual,omitempty"` // the title of a drawing in the conversation
	Commits int           `json:"commits,omitzero"` // of a push
	Did     string        `json:"did,omitempty"`    // the action of the browser tool or of the one for programs
	App     string        `json:"app,omitempty"`    // the program that it was done in
	Page    string        `json:"page,omitempty"`   // that it was done at
	Site    string        `json:"site,omitempty"`   // of another computer, where it was a press or words
	Judge   *judge.Ruling `json:"judge,omitempty"`
	// Unjudged tells that a command ran where it could write nothing, as no judge told whether it would.
	Unjudged bool `json:"unjudged,omitzero"`
	// Request is what the judge blocked, which the person can let pass once, and Scope where a command would have written.
	Request string   `json:"request,omitempty"`
	Scope   string   `json:"scope,omitempty"`
	Served  []string `json:"served,omitempty"` // the roles whose model served the call
	Denied  *int     `json:"judge_denials,omitempty"`
	Text    string   `json:"text,omitempty"` // the summary of the thinking, sent when a person opens it
	Call    int64    `json:"call"`
	Output  int64    `json:"output"`
	// Kept is what later conversations take in that the call wrote, told when the step is read: user or project for a
	// memory, skill/ and a name for one of skills/.
	Kept string `json:"kept,omitempty"`

	// What was kept right before the call that the backup of its turn leaves out: checkouts, what single files held, and those
	// of the project that are written down with what Theora's own tools change.
	tops []string
	was  map[string]turnFile
	own  []string
}

type stepChange struct {
	Added   int `json:"added"`
	Deleted int `json:"deleted"`
}

// stepKinds says what a tool does, by Theora's names and by the kinds agent CLIs give their own tools
// (agent_ is put before those). MCP tools and web tools go by their prefix; the rest are other.
var stepKinds = map[string]string{
	"read": "read", "search": "search", "write": "edit", "edit": "edit", "shell": "shell", "web_read": "web", "web_search": "web", browserTool: "browser", computerTool: "computer", delegateTool: "delegate",
	"agent_read": "read", "agent_search": "search", "agent_edit": "edit", "agent_write": "edit", "agent_move": "edit", "agent_delete": "edit",
	"agent_execute": "shell", "agent_shell": "shell", "agent_bash": "shell", "agent_fetch": "web", "agent_mcp": "mcp",
}

func stepKind(name string) string {
	if strings.HasPrefix(name, "mcp__") {
		return "mcp"
	}
	return cmp.Or(stepKinds[name], "other")
}

// targetKeys name the argument that says what a call is about, the first one present wins. Agents write
// the same names in their own case, which plainKey removes.
var (
	fileKeys   = []string{"path", "filepath", "targetfile", "absolutepath", "directorypath"}
	targetKeys = map[string][]string{
		"shell":    {"command", "commandline", "cmd"},
		"read":     fileKeys,
		"edit":     fileKeys,
		"search":   append([]string{"pattern", "query", "regex", "searchpath", "searchdirectory"}, fileKeys...),
		"web":      {"query", "url"},
		"delegate": {"title"},
		"other":    slices.Concat([]string{"id", "title", "name", "query"}, fileKeys, []string{"description", "choice", "text", "focus", "piece", "reason"}),
	}
)

func plainKey(key string) string { return strings.ToLower(strings.ReplaceAll(key, "_", "")) }

// stepTarget reads what a call is about from its arguments.
func stepTarget(kind string, call codex.Item) string {
	if name, ok := strings.CutPrefix(call.Name, "mcp__"); ok {
		server, tool, _ := strings.Cut(name, "__")
		return server + "/" + tool
	}
	var args map[string]json.RawMessage
	_ = json.Unmarshal([]byte(call.Arguments), &args)
	text := func(key string) string {
		for k, raw := range args {
			var s string
			if plainKey(k) == key && json.Unmarshal(raw, &s) == nil {
				return s
			}
			if plainKey(k) == key && !slices.Contains([]string{"", "null", "{}", "[]"}, string(raw)) {
				return string(raw)
			}
		}
		return ""
	}
	if kind == "mcp" {
		return strings.Trim(text("server")+"/"+text("tool"), "/")
	}
	for _, key := range targetKeys[kind] {
		if s := text(key); s != "" {
			return s
		}
	}
	// One Codex edit can change several files, and one registration be of several Tasks.
	var names []string
	for _, key := range []string{"changes", "tasks"} {
		var many []struct{ Path, Title string }
		_ = json.Unmarshal(args[key], &many)
		for _, one := range many {
			names = append(names, cmp.Or(one.Path, one.Title))
		}
	}
	return strings.Join(names, ", ")
}

// started notes a call the session is about to run.
func (l *live) started(call codex.Item, offset int64) {
	l.permitting(call.CallID)
	kind := stepKind(call.Name)
	l.step.Kind, l.step.Name, l.step.Target, l.step.Call = kind, call.Name, stepTarget(kind, call), offset
}

// permitting makes the step of a call id the one at work. A check can come before its call starts: reads that
// run together are all checked first, and an agent asks before it reports. A check without an id is the running call's.
func (l *live) permitting(callID string) {
	if callID == "" {
		return
	}
	if l.steps[callID] == nil {
		l.steps[callID] = &Step{}
	}
	l.step = l.steps[callID]
}

// blocked marks the step when a permission check answered instead of the tool.
func (s *Step) blocked(out string, err error) (string, error) {
	if out != "" {
		s.Status = "blocked"
	}
	return out, err
}

// ruled keeps what the judge scored. A judge that could not answer scored nothing.
func (s *Step) ruled(r judge.Ruling) {
	if r.Scores != nil {
		s.Judge = &r
	}
}

func (l *live) recordTool(ev session.Event) error {
	item := ev.Item
	step := l.steps[item.CallID]
	delete(l.steps, item.CallID)
	l.step = &Step{}
	if step != nil {
		defer l.settleOutside(l.ctx, step)
	}
	if step == nil || step.Name == "" {
		return nil // The turn ended before this call's turn came, so it never ran.
	}
	// A question and its answer already occupy a row in the conversation, as a plan does.
	if (step.Name == "ask_human" || step.Name == "plan") && !ev.ToolFailed {
		return nil
	}
	step.ended(ev)
	if l.judgeChanged {
		step.Denied = new(l.judgeDenials)
		l.judgeChanged = false
	}
	return l.Store.ConversationEvent(l.c.ID, "tool", "turn", step.Name, step)
}

// ended takes how the call came out.
func (s *Step) ended(ev session.Event) {
	failed := ev.ToolFailed && (ev.Work == nil || ev.Work.Exit == nil)
	if ev.Interrupted {
		s.Status = "stopped"
	} else if failed {
		s.Status = cmp.Or(s.Status, "failed")
	}
	s.Output = ev.Offset
	if ev.Timing != nil {
		s.Start, s.End = ev.Timing.Start, ev.Timing.End
	}
	s.observe(ev.Work, ev.Change)
	if s.Name == "search" && ev.Work == nil && !failed {
		s.Found = new(0)
	}
	if s.Name == "show_visual" && !failed {
		s.Visual = s.Target
	}
}

// observe takes what the session saw the call do.
func (s *Step) observe(work *session.WorkFact, change *linediff.Change) {
	if change != nil {
		s.Change = &stepChange{change.Added, change.Deleted}
	}
	if work == nil {
		return
	}
	s.Exit, s.Job, s.First, s.Last = work.Exit, work.Background, work.FirstLine, work.LastLine
	switch work.Action {
	case "search":
		s.Found, s.More = work.Found, work.More
	case "shell":
		s.Target = work.Command
	case "changed":
		s.Target = work.Path
	}
}

// StepDetail is what one tool call was given and gave back, read from the transcript when a person opens it.
type StepDetail struct {
	Input     json.RawMessage `json:"input,omitempty"`
	Output    string          `json:"output"`
	Patch     string          `json:"patch,omitempty"`
	Truncated bool            `json:"truncated,omitzero"`
	// Files hold a long command's whole output, of which the model saw a part.
	Files []string `json:"files,omitempty"`
}

var errNoStep = lang.Errorf("이 대화에 그런 기록이 없음: %w", fs.ErrNotExist)

// row reads one row of the conversation by the role it must have, and names the transcript it points into.
func (e *Engine) row(id string, event int64, role string, data any) (transcript string, err error) {
	c, err := e.Store.Conversation(id)
	if err != nil {
		return "", err
	}
	rows, err := e.Store.ConversationEvents(id, event+1, 1)
	if err != nil {
		return "", err
	}
	if len(rows) != 1 || rows[0].ID != event || rows[0].Role != role {
		return "", errNoStep
	}
	return filepath.Join(c.Dir, "transcript.jsonl"), json.Unmarshal(rows[0].Data, data)
}

func (e *Engine) step(id string, event int64) (string, Step, error) {
	var step Step
	path, err := e.row(id, event, "tool", &step)
	step.ID = event
	if step.Work != 0 && step.Name != delegateTool {
		path = workPath(filepath.Dir(path), step.Work)
	}
	return path, step, err
}

// Step reads one tool call's input and output, or the summary of the thinking.
func (e *Engine) Step(ctx context.Context, id string, event int64) (StepDetail, error) {
	path, step, err := e.step(id, event)
	if err != nil {
		return StepDetail{}, err
	}
	if step.Kind == "think" {
		return StepDetail{Output: step.Text}, nil
	}
	call, err := session.ReadItemAt(ctx, path, step.Call)
	if err != nil {
		return StepDetail{}, err
	}
	out, change, err := session.ReadOutputAt(ctx, path, step.Output)
	if err != nil {
		return StepDetail{}, err
	}
	return detailOf(call, out, change), nil
}

func detailOf(call codex.Item, out string, change *linediff.Change) StepDetail {
	// The transcript has only the labeled JSON, with no separate reader flag.
	if call.Name == "web_read" || call.Name == "web_search" || call.Name == browserTool || call.Name == computerTool || strings.HasPrefix(call.Name, "mcp__") {
		for _, l := range lang.Languages() {
			if data, found := strings.CutPrefix(out, externalLabel(l)); found && json.Valid([]byte(data)) {
				out = data
				break
			}
		}
	}
	d := StepDetail{Output: out, Files: session.OutputPaths(out)}
	if json.Valid([]byte(call.Arguments)) {
		d.Input = json.RawMessage(call.Arguments)
	}
	if change != nil {
		d.Patch, d.Truncated = change.Patch, change.Truncated
	}
	return d
}
