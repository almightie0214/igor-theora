package session

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/linediff"
)

// TurnEnd ends the turn of an assistant and not its session.
const TurnEnd Reason = "turn_end"

var (
	interrupted = lang.Errorf("사람이 멈춤")
	toolEnded   = lang.Errorf("도구가 턴을 끝냄")
)

// expandUserPath resolves ~ to profile, which the program's entry point checked is absolute.
func expandUserPath(profile, path string) string {
	name := filepath.ToSlash(path)
	if name != "~" && !strings.HasPrefix(name, "~/") {
		return path
	}
	return filepath.Join(profile, filepath.FromSlash(strings.TrimPrefix(name[1:], "/")))
}

func (s *conversation) runAssistant(ctx context.Context) (Result, error) {
	for {
		if s.waiting {
			if err := s.awaitMessage(ctx); err != nil {
				return failed(ctx, err)
			}
			s.languageChanged = nil // A new turn may have a different permission mode.
		}
		result, err := s.assistantTurn(ctx)
		if result.Reason != TurnEnd || err != nil {
			return result, err
		}
		s.waiting = true
	}
}

// awaitMessage starts the next turn with the first messages the caller sends: human words,
// or harness notices the human expects an answer to.
func (s *conversation) awaitMessage(ctx context.Context) error {
	s.record(Event{Idle: true, Interrupted: s.interrupted})
	s.interrupted = false
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case _, ok := <-s.Interrupt:
			if !ok {
				s.Interrupt = nil
			}
		case messages, ok := <-s.Inbox:
			if !ok {
				s.Inbox = nil
				continue
			}
			// A buffered click received while idle belongs to the previous turn.
			select {
			case <-s.Interrupt:
			default:
			}
			if messages[0].Compact {
				if err := s.compactIdle(ctx, messages[0].Text); err != nil {
					return err
				}
				s.record(Event{Idle: true})
				continue
			}
			for _, m := range messages {
				s.appendMessage(m)
				s.waiting = false
			}
			return s.log.err
		}
	}
}

// configureAssistant leaves the servers' tools as they are. A call to a server the person took away hears so.
func (s *conversation) configureAssistant() {
	s.languageChanged = lang.Watch()
	var servers []HarnessTool
	if len(s.mcpServers) > 0 {
		servers = slices.DeleteFunc(slices.Clone(s.Tools.Harness), func(t HarnessTool) bool { return !fromServer(t) })
	}
	s.Contract, s.Tools.Harness = s.AssistantPrompt()
	s.Tools.Harness = append(s.Tools.Harness, servers...)
}

func (s *conversation) needsPrompt() bool {
	return s.AssistantPrompt != nil && (s.languageChanged == nil || s.languageChanged())
}

// Include the external tools' question schemas before checking the language.
func (s *conversation) prompt() (string, []codex.ToolSpec) {
	for {
		if s.needsPrompt() {
			s.configureAssistant()
			s.builtins = assistantTools()
		}
		s.keepMissing()
		instructions, tools := s.instructions(), s.toolSpecs()
		if !s.needsPrompt() {
			return instructions, tools
		}
	}
}

func (s *conversation) updateInstructions(next string) {
	if s.Contract != "" && s.head.Instructions != next {
		s.external = ""
		s.head.Instructions = next
		s.log.add("instructions", next, nil)
	}
}

func (s *conversation) assistantTurn(ctx context.Context) (Result, error) {
	if s.BeginAssistantTurn != nil {
		// A memo from the previous, now canceled turn may still be using its provider.
		if s.pending != nil {
			<-s.pending.ready
		}
		if err := s.BeginAssistantTurn(&s.Session); err != nil {
			return failed(ctx, err)
		}
	}
	s.endChecked, s.cliEnd, s.refusals = false, Result{}, cliRefusals{}
	defer s.listen()()
	var result Result
	stopped, err := s.interruptible(ctx, func(turn context.Context) (err error) {
		result, err = s.run(turn)
		return err
	})
	if ctx.Err() != nil {
		return failed(ctx, ctx.Err())
	}
	if !stopped {
		return result, err
	}
	s.closeTurn(interrupted)
	s.interrupted = true
	return Result{Reason: TurnEnd}, s.log.err
}

// interruptible does work that the person may stop, and tells whether they did.
func (s *conversation) interruptible(ctx context.Context, work func(context.Context) error) (stopped bool, err error) {
	working, cancel := context.WithCancelCause(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		select {
		case _, ok := <-s.Interrupt:
			if ok {
				cancel(interrupted)
			}
		case <-working.Done():
		}
	}()
	err = work(working)
	cancel(nil)
	<-done
	return ctx.Err() == nil && errors.Is(context.Cause(working), interrupted), err
}

// A silent CLI gets one continuation, not a replay of the last request.
func (s *conversation) endTurn() (Reason, error) {
	if d := s.refusals.last; d != nil && !s.hurry.waiting() {
		if s.refusals.continued {
			s.record(Event{NoReply: d})
			return TurnEnd, s.log.err
		}
		s.refusals.continued = true
		return s.holdTurn(lang.Say("[하네스 알림] %q 요청이 거부됐다. 거부 이유: %q. 거부된 일은 다른 도구로도 다시 시도하지 말고, 이미 끝난 일을 반복하지 마세요. 허용된 나머지 일을 계속하고, 할 수 없는 일과 이유를 사람에게 알려 주세요.", d.operation(), strings.TrimPrefix(d.Reason, "error: ")))
	}
	if s.BeforeTurnEnd == nil || s.endChecked {
		return TurnEnd, nil
	}
	s.endChecked = true
	notice, err := s.BeforeTurnEnd()
	if err != nil || notice == "" {
		return TurnEnd, err
	}
	return s.holdTurn(notice)
}

func (s *conversation) holdTurn(notice string) (Reason, error) {
	item := message(notice)
	s.appendTail(s.log.writeEntry(entry[any]{Source: "harness", Item: item, Holds: true}), item, "")
	return "", s.log.err
}

// closeTurn ends a turn after which the model would go on. What it called and did not run ends for the reason.
func (s *conversation) closeTurn(why error) {
	s.work, s.toolMedia = nil, nil
	// The most recent response and its completed outputs are already durable.
	items := s.tail[s.recent:]
	done := make(map[string]bool)
	for _, item := range items {
		if item.Kind == "function_call_output" {
			done[item.CallID] = true
		}
	}
	for _, call := range items {
		if call.Kind != "function_call" || done[call.CallID] {
			continue
		}
		out := codex.Item{Kind: "function_call_output", Name: call.Name, CallID: call.CallID, Output: "error: " + why.Error()}
		s.appendItem("tool_output", out)
		s.record(Event{Item: &out, Offset: s.log.start(s.ids[len(s.ids)-1]), Interrupted: true, ToolFailed: true})
	}
	s.appendMedia()
	s.log.add("turn_end", why.Error(), nil)
}

// Delivered returns every human word and the last harness notice written to this transcript, also those the person went
// back over: they were heard. Human words can arrive out of order when some wait for the end of a turn.
func Delivered(ctx context.Context, path string) (human []int, notice int64, err error) {
	for line, err := range transcriptLines(ctx, path) {
		if err != nil {
			return nil, 0, err
		}
		source := rowSource(line)
		if source != "human" && source != "harness" {
			continue
		}
		var row struct{ Seq int }
		if err := json.Unmarshal(line, &row); err != nil {
			return nil, 0, err
		}
		if source == "human" {
			human = append(human, row.Seq)
		} else {
			notice = max(notice, int64(row.Seq))
		}
	}
	return human, notice, nil
}

// ReadItemAt reads one complete record using its persisted byte offset.
func ReadItemAt(ctx context.Context, path string, offset int64) (codex.Item, error) {
	row, err := readRowAt(ctx, path, offset)
	return row.Item, err
}

// ReadOutputAt reads what a tool call gave back and the lines it changed, by the output's byte offset.
// The marks Theora puts around an output for the model are taken off.
func ReadOutputAt(ctx context.Context, path string, offset int64) (string, *linediff.Change, error) {
	row, err := readRowAt(ctx, path, offset)
	return PlainOutput(row.Item.Output, row.Work), row.Change, err
}

// ReadMemoAt reads what a compaction kept, by its byte offset.
func ReadMemoAt(ctx context.Context, path string, offset int64) (Memo, error) {
	row, err := readRowAt(ctx, path, offset)
	if err == nil && row.Segment == nil {
		err = lang.Errorf("no compaction at %d", offset)
	}
	if err != nil {
		return Memo{}, err
	}
	return row.Segment.Note, nil
}

func readRowAt(ctx context.Context, path string, offset int64) (row entry[codex.Item], err error) {
	if err := ctx.Err(); err != nil {
		return row, err
	}
	f, err := os.Open(path)
	if err != nil {
		return row, err
	}
	defer f.Close()
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return row, err
	}
	line, err := bufio.NewReader(f).ReadBytes('\n')
	if err != nil {
		return row, err
	}
	return row, json.Unmarshal(line, &row)
}
