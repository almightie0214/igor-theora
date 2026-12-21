package conversation

import (
	"cmp"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/session"
)

func short(s string) string { return shortLine(s, 140) }

func shortLine(s string, limit int) string {
	one := []rune(strings.Join(strings.Fields(s), " "))
	if len(one) > limit {
		return string(one[:limit-1]) + "…"
	}
	return string(one)
}
func (l *live) record(ev session.Event) {
	switch {
	case ev.Human != nil:
		l.recordHuman(*ev.Human, ev.NewTurn)
	case ev.Delta != nil:
		l.recordDelta(*ev.Delta)
	case ev.Response != nil:
		l.leftover(ev.CLICleanupError())
		if err := l.Store.ConversationUsage(l.c.ID, "assistant", *ev.Response); err != nil {
			l.cancel(err)
		}
	case ev.Refused != nil:
		line := ev.Refused.Line()
		if err := l.Store.ConversationEvent(l.c.ID, "notice", "turn", line, map[string]string{"text": line}); err != nil {
			l.cancel(err)
		}
	case ev.RunningTools != nil:
		l.setActivity(toolActivity(ev.RunningTools))
	case ev.Idle:
		l.recordIdle(ev.Interrupted)
	case ev.Request != nil && !ev.Memo:
		l.mu.Lock()
		l.stream = nil
		l.preparing = false
		if l.pending == nil {
			l.status("working", "일하는 중")
		}
		l.mu.Unlock()
	case ev.Item != nil:
		if err := l.recordItem(ev); err != nil {
			l.cancel(err)
		}
	}
}

// StreamPart is one message of the reply being written: its words so far and when it began.
type StreamPart struct {
	Text string    `json:"text"`
	At   time.Time `json:"at"`
}

// StreamDelta is what the reply being written gained. Start is set when the text begins a new part.
type StreamDelta struct {
	Restart bool
	Start   *time.Time
	Text    string
}

func (l *live) recordDelta(ev codex.StreamEvent) {
	delta := StreamDelta{Restart: ev.Restart, Text: ev.Text}
	l.mu.Lock()
	if ev.Restart {
		l.stream = nil
	}
	if ev.Text != "" {
		if ev.Part || len(l.stream) == 0 {
			at := time.Now().UTC()
			l.stream = append(l.stream, StreamPart{At: at})
			delta.Start = &at
		}
		l.stream[len(l.stream)-1].Text += ev.Text
	}
	l.mu.Unlock()
	if l.Delta != nil {
		l.Delta(l.c.ID, delta)
	}
}

func (l *live) recordIdle(interrupted bool) {
	l.mu.Lock()
	l.stream = nil
	l.preparing = false
	l.idle, l.stopped = true, interrupted
	l.progress = Progress{}
	if l.pending == nil {
		l.status("idle", "기다림")
	}
	l.mu.Unlock()
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

func (l *live) recordHuman(word session.Message, newTurn bool) {
	l.mu.Lock()
	if newTurn || l.turnSeq == 0 {
		l.turnSeq = word.Seq
		l.turnTexts = nil
	}
	l.turnTexts = append(l.turnTexts, word.Text)
	l.mu.Unlock()
}

func (l *live) recordItem(ev session.Event) error {
	item := ev.Item
	switch item.Kind {
	case "message":
		err := l.Store.ConversationEvent(l.c.ID, "assistant", "turn", short(item.Text), map[string]int64{"offset": ev.Offset})
		l.mu.Lock()
		l.stream = nil
		l.mu.Unlock()
		return err
	case "function_call":
		// Each call is recorded as it starts; a call that ended without output leaves no roles behind.
		l.lastCall, l.lastCallOffset, l.served = *item, ev.Offset, nil
	case "function_call_output":
		return l.recordTool(ev)
	}
	return nil
}

func (l *live) recordTool(ev session.Event) error {
	item := ev.Item
	served := l.served
	call := l.lastCall
	if call.CallID != item.CallID {
		call = codex.Item{Name: item.Name, CallID: item.CallID}
	}
	// The question and its answer already occupy one row in the conversation.
	if call.Name == "ask_human" && !strings.HasPrefix(item.Output, "error:") {
		return nil
	}
	line := callSummary(call)
	var exit *int
	if ev.Work != nil {
		exit = ev.Work.Exit
	}
	if exit != nil {
		line += fmt.Sprintf(" (종료 %d)", *exit)
		if fault := ev.Work.Fault(); fault != "" {
			line += " · error: " + short(fault)
		}
	} else if data, ok := strings.CutPrefix(item.Output, externalLabel); ok {
		var result struct{ Found bool }
		if json.Unmarshal([]byte(data), &result) == nil {
			line += fmt.Sprintf(" · found=%t", result.Found)
		}
	} else if strings.HasPrefix(item.Output, "error:") {
		line += " · " + short(item.Output)
	}
	if strings.HasPrefix(item.Output, "MCP 호출 막힘:") || strings.HasPrefix(item.Output, "네트워크 막힘:") {
		first, _, _ := strings.Cut(item.Output, "\n")
		line += " · " + first
	}
	data := map[string]any{"name": call.Name, "summary": line, "exit_code": exit, "paths": outputPaths(item.Output)}
	if visual, ok := l.visual(item); ok {
		data["visual"] = visual
	}
	if len(served) > 0 {
		data["served"] = served
	}
	if l.judgeChanged {
		data["judge_denials"] = l.judgeDenials
		l.judgeChanged = false
	}
	return l.Store.ConversationEvent(l.c.ID, "tool", "turn", line, data)
}

// visual names the drawing of a show_visual call that succeeded: its title, and the call's
// transcript position, from which the console reads the markup.
func (l *live) visual(output *codex.Item) (map[string]any, bool) {
	var args struct{ Title string }
	if l.lastCall.CallID != output.CallID || l.lastCall.Name != "show_visual" || strings.HasPrefix(output.Output, "error:") ||
		json.Unmarshal([]byte(l.lastCall.Arguments), &args) != nil {
		return nil, false
	}
	return map[string]any{"title": args.Title, "offset": l.lastCallOffset}, true
}

func outputPaths(output string) []string {
	paths := []string{}
	for line := range strings.SplitSeq(output, "\n") {
		_, s, ok := strings.Cut(line, "; full output in ")
		if !ok {
			_, s, ok = strings.Cut(line, "; head and tail in ")
		}
		if ok {
			if path, ok := strings.CutSuffix(s, " ...]"); ok {
				paths = append(paths, path)
			}
		}
	}
	return paths
}
func callSummary(call codex.Item) string {
	if call.Name == "web_read" || call.Name == "web_search" {
		var web struct{ URL, Query string }
		_ = json.Unmarshal([]byte(call.Arguments), &web)
		if call.Name == "web_search" {
			return fmt.Sprintf("web_search %q", short(web.Query))
		}
		if u, err := webAddress(web.URL); err == nil {
			return "web_read " + u.Hostname()
		}
	}
	return strings.TrimSpace(call.Name + " " + short(callTarget(call)))
}

func callTarget(call codex.Item) string {
	var a struct {
		Path, Command, CommandLine, TargetFile, AbsolutePath, DirectoryPath, SearchPath, SearchDirectory, Pattern, ID, Title json.RawMessage
		CommandLineSnake                                                                                                     json.RawMessage `json:"command_line"`
	}
	_ = json.Unmarshal([]byte(call.Arguments), &a)
	data := cmp.Or(string(a.Command), string(a.CommandLine), string(a.CommandLineSnake),
		string(a.Path), string(a.TargetFile), string(a.AbsolutePath), string(a.DirectoryPath), string(a.SearchPath), string(a.SearchDirectory),
		string(a.Pattern), string(a.ID), string(a.Title))
	var s string
	if json.Unmarshal([]byte(data), &s) != nil {
		s = data
	}
	return s
}
