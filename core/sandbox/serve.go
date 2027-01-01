package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"

	"github.com/almightie0214/igor-theora/core/lang"
)

type server struct {
	pages   TakePages
	env     map[string]string
	state   string
	spawned map[uint64]*spawned
	jobs    sync.Map // request ID to *process
	wg      sync.WaitGroup
	out     *json.Encoder
	mu      sync.Mutex
}

func Serve(pipe string, pages TakePages) error {
	input, err := openInput(pipe)
	if err != nil {
		return err
	}
	defer input.Close()
	in := json.NewDecoder(input)
	s := server{out: json.NewEncoder(os.Stdout), spawned: make(map[uint64]*spawned), pages: pages}
	if err := s.out.Encode("ready"); err != nil {
		return err
	}
	var init request
	if err := in.Decode(&init); err != nil {
		return err
	}
	lang.Set(init.Language)
	env, err := initialize(init)
	if send := s.respond(response{ID: init.ID}, err); err != nil || send != nil {
		return send
	}
	s.env = env
	s.state = init.Folders.State
	ctx, cancel := context.WithCancel(context.Background())
	defer func() {
		cancel()
		for _, p := range s.spawned {
			p.close()
		}
		s.wg.Wait()
	}()
	for {
		var req request
		if err := in.Decode(&req); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		lang.Set(req.Language)
		if err := s.dispatch(ctx, req); err != nil {
			return err
		}
	}
}

func (s *server) runShell(ctx context.Context, req request) error {
	res := response{ID: req.ID}
	var printed io.Writer
	var foreground *printedOutput
	send := printer(func(data []byte) { s.respond(response{Printed: req.ID, Data: data}, nil) })
	if req.Op == "background" {
		printed = send
	} else if req.PrintOutput {
		foreground = &printedOutput{send: send}
		printed = foreground
	}
	p, err := startShell(ctx, req, s.env, s.state, printed)
	if err != nil {
		if foreground != nil {
			foreground.close()
		}
		return s.respond(res, err)
	}
	s.jobs.Store(req.ID, p)
	s.wg.Go(func() {
		p.wait()
		if foreground != nil {
			foreground.close()
		}
		if p.inBackground() {
			s.respond(response{Finished: req.ID, Result: Result{Exit: p.exit, Stopped: p.stopped, Note: p.note}}, nil)
			return
		}
		s.jobs.Delete(req.ID)
		result, err := p.output()
		result.ID = req.ID
		s.respond(result, err)
	})
	if req.Op == "background" {
		return s.respond(res, nil)
	}
	return nil
}

// leave answers a foreground command that still runs, which goes on in the background. Under the lock its end is told after
// that. The result of one that ended is on its way.
func (s *server) leave(id uint64, p *process) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	select {
	case <-p.done:
		return nil
	default:
	}
	if p.background {
		return nil
	}
	p.background = true
	return s.respond(response{ID: id, Result: Result{Left: id}}, nil)
}

func (s *server) respond(res response, err error) error {
	// The exit code stays as the command returned it. Done tells whether there is one.
	if err != nil {
		res.Error = err.Error()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.out.Encode(res)
}

func initialize(req request) (map[string]string, error) {
	if req.Op == "init-host" {
		return hostEnv, os.Chdir(req.Dir)
	}
	if req.Op != "init" {
		return nil, errors.New("worker requires init")
	}
	if err := checkUnreadable(req.Secrets, true); err != nil {
		return nil, err
	}
	if err := checkUnreadable(req.Private, false); err != nil {
		return nil, err
	}
	if err := os.Chdir(req.Dir); err != nil {
		return nil, err
	}
	return req.Folders.prepare()
}

func (s *server) dispatch(ctx context.Context, req request) error {
	res := response{ID: req.ID}
	switch req.Op {
	case "spawn", "process-read", "process-stderr", "process-stop", "process-write", "process-close":
		return s.processRequest(req)
	case "format-output":
		output := shellOutput{state: s.state, stem: fmt.Sprintf("%d-mcp", req.ID)}
		output.Write(req.Data)
		res.Data, _ = output.drain().excerpt()
		return s.respond(res, nil)
	case "run", "background":
		return s.runShell(ctx, req)
	case "cancel", "leave", "output", "stop", "status":
		v, found := s.jobs.Load(req.Target)
		if !found {
			return s.respond(res, lang.Errorf("unknown shell id %d", req.Target))
		}
		p := v.(*process)
		if req.Op == "leave" {
			return errors.Join(s.leave(req.Target, p), s.respond(res, nil))
		}
		if req.Op != "cancel" && !p.inBackground() {
			return s.respond(res, lang.Errorf("shell id %d is not a background command", req.Target))
		}
		if req.Op == "status" {
			status, err := p.status()
			if status.Done && status.Exit != 0 {
				status.Stdout = p.stdout.prefix()
				status.Stderr = p.stderr.prefix()
			}
			status.ID = req.ID
			return s.respond(status, err)
		}
		if req.Op != "output" {
			p.cancel()
			// The request loop must keep serving output, new commands and other
			// cancellations while the process tree is winding down.
			s.wg.Go(func() { <-p.done; s.respond(res, p.err) })
			return nil
		}
		out, err := p.output()
		if out.Done {
			s.jobs.Delete(req.Target)
		}
		out.ID = req.ID
		return s.respond(out, err)
	default:
		return s.dispatchFile(req)
	}
}

func (s *server) dispatchFile(req request) error {
	run := func() error {
		res := response{ID: req.ID}
		err := s.fileRequest(req, &res)
		return s.respond(res, err)
	}
	switch req.Op {
	case "read", "lines", "pages", "search":
		// The session bounds file queries and drains them before any write.
		s.wg.Go(func() { run() })
		return nil
	}
	return run()
}

func readFile(path string, limit int64) ([]byte, error) {
	if limit == 0 {
		return os.ReadFile(path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if int64(len(data)) > limit {
		return nil, lang.Errorf("file exceeds %d byte limit", limit)
	}
	return data, err
}

func (s *server) fileRequest(req request, res *response) error {
	switch req.Op {
	case "read":
		var err error
		res.Data, err = readFile(req.Path, req.Limit)
		return err
	case "mkdir":
		return os.MkdirAll(req.Path, 0755)
	case "write":
		if err := os.MkdirAll(filepath.Dir(req.Path), 0755); err != nil {
			return err
		}
		return writeWorkerFile(req.Path, req.Data)
	case "edit":
		return applyEdits(req.Path, req.Edits)
	case "search":
		var err error
		res.Search, err = searchSource(req)
		return err
	case "pages":
		pages, err := s.pages(req.Path, req.First, req.Last, req.Limit)
		res.Pages = &pages
		return err
	case "lines":
		data, cut, err := readLines(req)
		res.Truncated = cut
		res.Data = []byte(data)
		return err
	default:
		return fmt.Errorf("unknown operation %q", req.Op)
	}
}
