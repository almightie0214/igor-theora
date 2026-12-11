package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"time"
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
			w.mu.Unlock()
			w.input.Close()
			return
		}
		if c := w.commands[res.Finished]; c != nil {
			c.active = false
			c.end(res)
		}
		ch := w.pending[res.ID]
		delete(w.pending, res.ID)
		w.mu.Unlock()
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
	case "run":
		w.commands[req.ID] = &runningCommand{line: req.Line, active: true}
	case "background":
		w.commands[req.ID] = &runningCommand{line: req.Line, active: true, background: true, started: time.Now()}
	case "spawn":
		w.commands[req.ID] = &runningCommand{line: strings.Join(req.Argv, " "), active: true}
	}
	w.pending[req.ID] = ch
	w.mu.Unlock()
	w.writeMu.Lock()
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
		// A background command that failed to start never ran.
		w.mu.Lock()
		delete(w.commands, res.ID)
		w.mu.Unlock()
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
// done means it never started or its end was lost.
func (w *Worker) Run(ctx context.Context, c Command) (Result, bool, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, false, err
	}
	id := w.next.Add(1)
	ch, err := w.send(request{ID: id, Op: "run", Command: c})
	if err != nil {
		return Result{}, false, err
	}
	stop := context.AfterFunc(ctx, func() { _, _ = w.call(request{Op: "cancel", Target: id}) })
	defer stop()
	res, err := w.reply(ch)
	w.commandResult(id, &res.Result, true)
	return res.Result, res.Done, err
}

// Job is a background command as the worker last reported it.
type Job struct {
	Command   string    `json:"command"`
	StartedAt time.Time `json:"started_at"`
	EndedAt   time.Time `json:"ended_at,omitzero"`
	Exit      int       `json:"exit_code"`
	Stopped   string    `json:"stopped,omitempty"`
	Error     string    `json:"error,omitempty"`
}

// Jobs lists the background commands started on this worker, oldest first.
// ponytail: ended commands stay until the worker closes; prune them if a session starts thousands.
func (w *Worker) Jobs() []Job {
	w.mu.Lock()
	defer w.mu.Unlock()
	jobs := []Job{}
	for _, id := range slices.Sorted(maps.Keys(w.commands)) {
		if c := w.commands[id]; c.background {
			jobs = append(jobs, Job{Command: c.line, StartedAt: c.started, EndedAt: c.ended, Exit: c.exit, Stopped: c.stopped, Error: c.err})
		}
	}
	return jobs
}

func (w *Worker) Background(c Command) (uint64, error) {
	res, err := w.call(request{Op: "background", Command: c})
	if err != nil {
		return 0, err
	}
	return res.ID, nil
}

// Output consumes new output. The final read releases the command ID.
func (w *Worker) Output(id uint64) (Result, bool, error) {
	res, err := w.call(request{Op: "output", Target: id})
	w.commandResult(id, &res.Result, res.Done)
	return res.Result, res.Done, err
}

func (w *Worker) Stop(id uint64) error {
	res, err := w.call(request{Op: "stop", Target: id})
	if err == nil {
		w.mu.Lock()
		if c := w.commands[id]; c != nil {
			c.end(res)
		}
		w.mu.Unlock()
	}
	return err
}

// end records a background command's end once, from its finish notice or its stop reply.
func (c *runningCommand) end(res response) {
	if c.background && c.ended.IsZero() {
		c.ended, c.exit, c.stopped, c.err = time.Now(), res.Exit, res.Stopped, res.Error
	}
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

func (w *Worker) WriteFile(path string, data []byte) error {
	_, err := w.call(request{Op: "write", Path: path, Data: data})
	return err
}

func (w *Worker) Edit(path, old, replacement string) error {
	_, err := w.call(request{Op: "edit", Path: path, Old: old, New: replacement})
	return err
}
