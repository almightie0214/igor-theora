package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
)

func (w *Worker) receive(dec *json.Decoder, reader *os.File) {
	defer reader.Close()
	for {
		var res response
		err := dec.Decode(&res)
		w.mu.Lock()
		if err != nil {
			w.broken = fmt.Errorf("worker connection: %w", err)
			for _, ch := range w.pending {
				close(ch)
			}
			clear(w.pending)
			finished := w.finished
			w.mu.Unlock()
			w.input.Close()
			if finished != nil {
				finished(0, Result{Stopped: "closed"})
			}
			return
		}
		if res.Printed != 0 {
			printed := w.printed
			command := w.commands[res.Printed]
			w.mu.Unlock()
			if command != nil && command.printed != nil {
				command.printed(res.Data)
			} else if printed != nil {
				printed(res.Printed, res.Data)
			}
			continue
		}
		if c := w.commands[res.Finished]; c != nil {
			c.end()
		}
		var left func(uint64)
		if c := w.commands[res.Left]; c != nil {
			left = c.left
		}
		finished := w.finished
		ch := w.pending[res.ID]
		delete(w.pending, res.ID)
		w.mu.Unlock()
		if left != nil {
			left(res.Left)
		}
		if res.Finished != 0 && finished != nil {
			finished(res.Finished, res.Result)
		}
		if ch != nil {
			ch <- res
		}
	}
}

func (w *Worker) send(req request) (<-chan response, error) {
	ch := make(chan response, 1)
	w.mu.Lock()
	if err := w.broken; err != nil {
		w.mu.Unlock()
		return nil, err
	}
	switch req.Op {
	case "run", "background":
		cmd := &runningCommand{line: req.Line, left: req.Left, ended: make(chan struct{})}
		if req.PrintOutput {
			cmd.printed = req.Printed
		}
		w.commands[req.ID] = cmd
	case "spawn":
		w.commands[req.ID] = &runningCommand{line: strings.Join(req.Argv, " "), ended: make(chan struct{})}
	}
	w.pending[req.ID] = ch
	w.mu.Unlock()
	w.writeMu.Lock()
	req.Language = lang.Current()
	err := json.NewEncoder(w.input).Encode(req)
	w.writeMu.Unlock()
	if err != nil {
		w.input.Close()
		return nil, err
	}
	return ch, nil
}

func (w *Worker) reply(ch <-chan response) (response, error) {
	res, ok := <-ch
	if !ok {
		w.mu.Lock()
		defer w.mu.Unlock()
		return res, w.broken
	}
	if res.Error != "" {
		w.commandResult(res.ID, &res.Result, true)
		return res, errors.New(res.Error)
	}
	return res, nil
}

func (w *Worker) call(req request) (response, error) {
	req.ID = w.next.Add(1)
	ch, err := w.send(req)
	if err != nil {
		return response{}, err
	}
	return w.reply(ch)
}

// Run reports done when the command ran to an exit code. An error without
// done means it never started or its end was lost. A command that was left has a number in the result, and neither.
func (w *Worker) Run(ctx context.Context, c Command) (Result, bool, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, false, err
	}
	id := w.next.Add(1)
	ch, err := w.send(request{ID: id, Op: "run", Command: c, PrintOutput: c.Printed != nil})
	if err != nil {
		return Result{}, false, err
	}
	stop := context.AfterFunc(ctx, func() { _, _ = w.call(request{Op: "cancel", Target: id}) })
	defer stop()
	if c.Leave != nil {
		defer context.AfterFunc(c.Leave, func() { _, _ = w.call(request{Op: "leave", Target: id}) })()
	}
	res, err := w.reply(ch)
	w.commandResult(id, &res.Result, res.Left == 0)
	return res.Result, res.Done, err
}

// OnFinish has f called with each background command's id and end, as the worker reports it.
// Spawned processes report an empty result. ID zero means the worker disconnected.
func (w *Worker) OnFinish(f func(id uint64, end Result)) {
	w.mu.Lock()
	w.finished = f
	w.mu.Unlock()
}

// OnOutput has f called with each background command's id and output as it is written.
// The model's own reads of that output are not affected.
func (w *Worker) OnOutput(f func(id uint64, data []byte)) {
	w.mu.Lock()
	w.printed = f
	w.mu.Unlock()
}

// StartBackground starts c. started, when set, receives the command's id before the request
// goes out, so an owner that records commands has it before the worker can report its end.
func (w *Worker) StartBackground(c Command, started func(id uint64)) (uint64, string, error) {
	note := w.Note
	w.Note = ""
	id := w.next.Add(1)
	if started != nil {
		started(id)
	}
	ch, err := w.send(request{ID: id, Op: "background", Command: c})
	if err == nil {
		_, err = w.reply(ch)
	}
	return id, note, err
}

// Output consumes new output. The final read releases the command ID.
func (w *Worker) Output(id uint64) (Result, bool, error) {
	res, err := w.call(request{Op: "output", Target: id})
	w.commandResult(id, &res.Result, res.Done)
	return res.Result, res.Done, err
}

func (w *Worker) Stop(id uint64) error {
	// The worker acknowledges the stop once the process group has exited.
	_, err := w.call(request{Op: "stop", Target: id})
	return err
}

// Status observes a background command without draining its pending output.
func (w *Worker) Status(id uint64) (Result, bool, error) {
	res, err := w.call(request{Op: "status", Target: id})
	w.mu.Lock()
	if c := w.commands[id]; c != nil {
		res.Note = joinNotes(res.Note, c.denied)
	}
	w.mu.Unlock()
	return res.Result, res.Done, err
}

func (w *Worker) ReadFile(path string, limit int64) ([]byte, error) {
	res, err := w.call(request{Op: "read", Path: path, Limit: limit})
	return res.Data, err
}

func (w *Worker) MakeDirectory(path string) error {
	_, err := w.call(request{Op: "mkdir", Path: path})
	return err
}

func (w *Worker) WriteFile(path string, data []byte) error {
	_, err := w.call(request{Op: "write", Path: path, Data: data})
	return err
}

func (w *Worker) EditMany(path string, edits []Edit) error {
	_, err := w.call(request{Op: "edit", Path: path, Edits: edits})
	return err
}

func (w *Worker) Search(path, pattern, glob string, around int) (*SearchResult, error) {
	res, err := w.call(request{Op: "search", Path: path, Pattern: pattern, Glob: glob, ContextLines: around})
	return res.Search, err
}

// ReadPages gives pages of a PDF that take no more bytes than limit, the first ones where none are named.
func (w *Worker) ReadPages(path string, first, last int, limit int64) (PDFPages, error) {
	res, err := w.call(request{Op: "pages", Path: path, First: first, Last: last, Limit: limit})
	if err != nil {
		return PDFPages{}, err
	}
	return *res.Pages, nil
}

func (w *Worker) ReadLines(path string, first, last int) (string, bool, error) {
	res, err := w.call(request{Op: "lines", Path: path, First: first, Last: last})
	return string(res.Data), res.Truncated, err
}
