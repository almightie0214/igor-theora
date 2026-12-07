package session

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/sandbox"
)

const errorOutputLines = 4
const errorOutputBytes = 8 << 10 // Match the worker stream budget even across background polls.

// WorkFact describes an observed worker operation. A running background
// command has no exit code until the worker reports its completion.
type WorkFact struct {
	stdoutPrefix, stderrPrefix string
	Item                       int    `json:"item"`
	ReadItem                   int    `json:"read_item,omitzero"`
	ChangedItem                int    `json:"changed_item,omitzero"`
	Action                     string `json:"action"`
	Path                       string `json:"path,omitempty"`
	Command                    string `json:"command,omitempty"`
	Background                 uint64 `json:"background_id,omitzero"`
	Exit                       *int   `json:"exit_code,omitempty"`
	Stopped                    string `json:"stopped,omitempty"`
	Error                      string `json:"error,omitempty"`
}

func (f *WorkFact) finish(res sandbox.Result, err error) {
	f.Exit = new(res.Exit)
	f.Stopped = res.Stopped
	if res.Exit == 0 && res.Stopped == "" && err == nil {
		return
	}
	f.Error = cmp.Or(firstLines(f.stderrPrefix, string(res.Stderr)), firstLines(f.stdoutPrefix, string(res.Stdout)))
	if err != nil {
		f.Error = strings.TrimSpace(err.Error() + "\n" + f.Error)
	}
}

func firstLines(prefix, chunk string) string {
	text := prefix + chunk
	lines := strings.SplitN(text, "\n", errorOutputLines+1)
	if len(lines) > errorOutputLines {
		text = strings.Join(lines[:errorOutputLines], "\n") + "\n"
	}
	if len(text) > errorOutputBytes {
		end := errorOutputBytes
		for end > 0 && !utf8.RuneStart(text[end]) {
			end--
		}
		text = text[:end]
	}
	return text
}

func (s *conversation) shell(ctx context.Context, a arguments) (string, *Report) {
	c := sandbox.Command{Line: a.text["command"], Dir: a.text["dir"], Env: a.env, Timeout: a.timeout, Stall: s.Tools.Stall}
	fact := &WorkFact{Action: "shell", Command: c.Line}
	s.work = fact
	if a.background {
		id, err := s.Tools.Executor.Background(c)
		if err != nil {
			fact.Error = err.Error()
			return "error: " + err.Error(), nil
		}
		public := id
		for {
			if _, used := s.backgroundIDs[public]; !used {
				break
			}
			public++
		}
		s.backgroundIDs[public] = id
		fact.Background = public
		return fmt.Sprintf("id=%d", public), nil
	}
	res, err := s.Tools.Executor.Run(ctx, c)
	fact.finish(res, err)
	return shellResult(res, true, err), nil
}

func (s *conversation) shellOutput(id uint64) string {
	workerID, err := s.backgroundID(id)
	if err != nil {
		return "error: " + err.Error()
	}
	res, done, err := s.Tools.Executor.Output(workerID)
	if fact, ok := s.background[id]; ok {
		if done {
			fact.finish(res, err)
			s.work = &fact
			delete(s.background, id)
		} else {
			fact.stdoutPrefix = firstLines(fact.stdoutPrefix, string(res.Stdout))
			fact.stderrPrefix = firstLines(fact.stderrPrefix, string(res.Stderr))
			s.background[id] = fact
		}
	}
	return shellResult(res, done, err)
}

func (s *conversation) stopBackground(id uint64) error {
	workerID, err := s.backgroundID(id)
	if err != nil {
		return err
	}
	if err := s.Tools.Executor.Stop(workerID); err != nil {
		return err
	}
	fact, tracked := s.background[id]
	if !tracked {
		return nil
	}
	// Stop waits for process exit. Leave its output available to shell_output.
	delete(s.background, id)
	res, done, err := s.Tools.Executor.Status(workerID)
	if done {
		fact.finish(res, err)
		s.work = &fact
	}
	return err
}

func (s *conversation) finishBackground() error {
	var errs []error
	for id := range s.background {
		s.work = nil
		if err := s.stopBackground(id); err != nil {
			errs = append(errs, err)
		}
		if s.work != nil {
			item := message(fmt.Sprintf("background %d ended with code %d", id, *s.work.Exit))
			s.work.Item = len(s.log.ends)
			s.log.add("status", item, s.work)
			s.record(Event{Item: &item, Work: s.work})
		}
	}
	return errors.Join(errs...)
}

// Status does not consume pending stdout or stderr.
func (s *conversation) backgroundFacts() []WorkFact {
	var facts []WorkFact
	for id, fact := range s.background {
		if fact.Exit != nil {
			continue
		}
		res, done, err := s.Tools.Executor.Status(s.backgroundIDs[id])
		if done {
			fact.finish(res, err)
		} else if err != nil {
			fact.Error = err.Error()
		}
		if done || err != nil {
			original := message(fmt.Sprintf("background %d: %s", id, shellResult(res, done, err)))
			fact.Item = len(s.log.ends)
			s.log.add("status", original, &fact)
			s.record(Event{Item: &original, Work: &fact})
			s.background[id] = fact
		}
		facts = append(facts, fact)
	}
	slices.SortFunc(facts, func(a, b WorkFact) int { return cmp.Compare(a.Background, b.Background) })
	return facts
}

func (s *conversation) backgroundID(id uint64) (uint64, error) {
	workerID, ok := s.backgroundIDs[id]
	if !ok {
		return id, nil
	}
	if workerID == 0 {
		return 0, fmt.Errorf("백그라운드 명령 %d은 하네스가 다시 시작되어 끊겼다", id)
	}
	return workerID, nil
}
