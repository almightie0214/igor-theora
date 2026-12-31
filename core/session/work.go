package session

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

const errorOutputLines = 4
const errorOutputBytes = 8 << 10 // Match the worker stream budget even across background polls.

// WorkFact describes an observed worker operation. A running background
// command has no exit code until the worker reports its completion.
type WorkFact struct {
	Search                     []searchSpan `json:"search,omitempty"`
	Found                      *int         `json:"found,omitempty"` // matched lines, and whether there are more than the output shows
	More                       bool         `json:"more,omitzero"`
	stdoutPrefix, stderrPrefix string
	Item                       int    `json:"item"`
	Verify                     bool   `json:"verify,omitempty"`
	Dir                        string `json:"dir,omitempty"`
	Action                     string `json:"action"`
	FirstLine                  int    `json:"first_line,omitempty"`
	LastLine                   int    `json:"last_line,omitempty"`
	Path                       string `json:"path,omitempty"`
	Command                    string `json:"command,omitempty"`
	Background                 uint64 `json:"background_id,omitzero"`
	Exit                       *int   `json:"exit_code,omitempty"`
	Stopped                    string `json:"stopped,omitempty"`
	Output                     string `json:"output,omitempty"` // first lines of a failed or stopped command's output
	Error                      string `json:"error,omitempty"`  // the worker's error, with or without an exit code
}

// ended reports whether the command's end was observed, with or without an exit code.
func (f WorkFact) ended() bool { return f.Exit != nil || f.Error != "" }

// Fault is the first line of the worker's error: the command did not start,
// its end was lost, or the worker failed around a command that returned an exit code.
func (f WorkFact) Fault() string {
	first, _, _ := strings.Cut(f.Error, "\n")
	return first
}

// finish records how a command ended. Without done it has no exit code, only the error.
func (f *WorkFact) finish(res sandbox.Result, done bool, err error) {
	if err != nil {
		f.Error = err.Error()
	}
	if !done {
		return
	}
	f.Exit = new(res.Exit)
	f.Stopped = res.Stopped
	if res.Exit != 0 || res.Stopped != "" {
		f.Output = cmp.Or(firstLines(f.stderrPrefix, string(res.Stderr)), firstLines(f.stdoutPrefix, string(res.Stdout)))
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

func (s *conversation) shell(ctx context.Context, e Executor, a arguments) string {
	c := sandbox.Command{Line: a.text["command"], Dir: a.text["dir"], Stdin: a.text["stdin"], Env: a.env, Timeout: a.timeout, Stall: s.Tools.Stall}
	if s.Role == "reviewer" && !a.background && !a.timeoutSet {
		c.Timeout = 3 * time.Minute
	}
	fact := &WorkFact{Action: "shell", Command: c.Line, Verify: a.verify, Dir: c.Dir}
	s.work = fact
	if a.background {
		id, note, err := e.StartBackground(c, nil)
		if note != "" {
			note = "\n" + note
		}
		if err != nil {
			fact.Error = err.Error()
			return "error: " + err.Error() + note
		}
		fact.Background = s.numberBackground(id)
		return fmt.Sprintf("id=%d%s", fact.Background, note)
	}
	if s.Role == "assistant" {
		var left func() bool
		c.Leave, left = s.hurry.during(ctx)
		defer left()
	}
	res, done, err := e.Run(ctx, c)
	if res.Left != 0 {
		fact.Background = s.numberBackground(res.Left)
		note := lang.Say("사람이 말을 보내 이 명령을 기다리지 않고 백그라운드로 넘김. 명령은 멈추지 않고 계속 돈다. 바로 뒤의 말을 읽고 계속 둘지 정한다. 출력은 shell_output으로 읽고, 필요 없으면 shell_stop으로 끝낸다. 결과가 있어야 하는 일이면 끝난 것을 확인한 뒤에 답을 마친다.")
		return strings.TrimSpace(fmt.Sprintf("id=%d\n%s\n%s", fact.Background, note, res.Note))
	}
	fact.finish(res, done, err)
	return shellResult(res, done, err)
}

// numberBackground gives a command of the worker the number the model knows it by.
func (s *conversation) numberBackground(id uint64) uint64 {
	public := uint64(len(s.backgroundIDs) + 1)
	for {
		if _, used := s.backgroundIDs[public]; !used {
			break
		}
		public++
	}
	s.backgroundIDs[public] = id
	return public
}

func (s *conversation) shellOutput(ctx context.Context, id uint64) ToolResult {
	if status, ok := s.completed[id]; ok {
		return status
	}
	e, workerID, err := s.backgroundWorker(id)
	if err != nil {
		return ToolResult{Failed: true, Text: "error: " + err.Error()}
	}
	res, done, err := e.Output(workerID)

	waiting, left := s.hurry.during(ctx)
	defer left()
	deadline := time.Now().Add(30 * time.Second)
	for err == nil && !done && !backgroundOutputReady(res) && time.Now().Before(deadline) {
		select {
		case <-waiting.Done():
			if ctx.Err() != nil {
				return ToolResult{Failed: true, Text: "error: " + ctx.Err().Error()}
			}
			deadline = time.Time{} // What there is so far goes with the words.
		case <-time.After(100 * time.Millisecond):
			var next sandbox.Result
			next, done, err = e.Output(workerID)
			next.Stdout = append(res.Stdout, next.Stdout...)
			next.Stderr = append(res.Stderr, next.Stderr...)
			next.Truncated = next.Truncated || res.Truncated
			res = next
		}
	}
	if fact, ok := s.background[id]; ok {
		if done || err != nil {
			fact.finish(res, done, err)
			s.work = &fact
			delete(s.background, id)
		} else {
			fact.stdoutPrefix = firstLines(fact.stdoutPrefix, string(res.Stdout))
			fact.stderrPrefix = firstLines(fact.stderrPrefix, string(res.Stderr))
			s.background[id] = fact
		}
	}
	return ToolResult{Text: shellResult(res, done, err), Failed: !done && err != nil}
}

// Return complete lines promptly (including server readiness), but collect
// partial progress writes until exit, the byte budget, or the polling deadline.
func backgroundOutputReady(res sandbox.Result) bool {
	return res.Note != "" || len(res.Stdout)+len(res.Stderr) >= errorOutputBytes ||
		bytes.ContainsAny(res.Stdout, "\n") || bytes.ContainsAny(res.Stderr, "\n")
}

// stopBackground returns how a tracked command ended, in the same words as
// its other results, once its end is known.
func (s *conversation) stopBackground(id uint64) (string, error) {
	if status, ok := s.completed[id]; ok {
		return status.Text, nil
	}
	e, workerID, err := s.backgroundWorker(id)
	if err != nil {
		return "", err
	}
	if err := e.Stop(workerID); err != nil {
		return "", err
	}
	// Stop waits for process exit. Leave its output available to shell_output.
	res, done, err := e.Status(workerID)
	fact, tracked := s.background[id]
	if !tracked {
		return res.Note, err
	}
	delete(s.background, id)
	if !done && err == nil {
		return "", nil
	}
	fact.finish(res, done, err)
	s.work = &fact
	return shellResult(res, done, err), err
}

func (s *conversation) finishBackground() error {
	var errs []error
	for id := range s.background {
		s.work = nil
		result, err := s.stopBackground(id)
		if err != nil {
			errs = append(errs, err)
		}
		if s.work != nil {
			item := message(lang.Say("background %d: %s", id, result))
			s.work.Item = len(s.log.ends)
			s.log.add("status", item, s.work)
			s.recordCompletion(item, s.work)
		}
	}
	return errors.Join(errs...)
}

func (s *conversation) backgroundFacts() []WorkFact {
	facts := make([]WorkFact, 0, len(s.background))
	for _, fact := range s.background {
		facts = append(facts, fact)
	}
	slices.SortFunc(facts, func(a, b WorkFact) int { return cmp.Compare(a.Background, b.Background) })
	return facts
}

func (s *conversation) backgroundWorker(id uint64) (Executor, uint64, error) {
	workerID, ok := s.backgroundIDs[id]
	if !ok {
		workerID = id
	} else if workerID == 0 {
		return nil, 0, lang.Errorf("백그라운드 명령 %d은 하네스가 다시 시작되어 끊겼다", id)
	}
	e, err := s.Tools.OpenExecutor()
	return e, workerID, err
}
