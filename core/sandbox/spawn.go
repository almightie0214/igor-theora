package sandbox

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
)

type spawned struct {
	input  io.WriteCloser
	output *os.File
	stderr *os.File
	log    *os.File
	kill   func()
	done   chan struct{}
	exit   error
}

func startProcess(req request, defaults map[string]string, log *os.File) (*spawned, error) {
	if len(req.Argv) == 0 {
		return nil, errors.New("empty process command")
	}
	cmd := exec.Command(req.Argv[0], req.Argv[1:]...)
	var err error
	cmd.Env, err = childEnv(defaults, req.Env)
	if err != nil {
		return nil, err
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer writer.Close()
	childInput, input, err := os.Pipe()
	if err != nil {
		reader.Close()
		return nil, err
	}
	defer childInput.Close()
	cmd.Stdin = childInput
	stderr, errWriter, err := os.Pipe()
	if err != nil {
		reader.Close()
		input.Close()
		return nil, err
	}
	defer errWriter.Close()
	cmd.Stdout, cmd.Stderr = writer, errWriter
	job, err := startJob(cmd, false)
	if err != nil {
		reader.Close()
		input.Close()
		stderr.Close()
		return nil, err
	}
	p := &spawned{input: input, output: reader, stderr: stderr, log: log, done: make(chan struct{}), kill: sync.OnceFunc(func() { job.close() })}
	go func() {
		err := job.waitSuccess()
		p.kill()
		p.exit = errors.Join(err, input.Close())
		close(p.done)
	}()
	return p, nil
}

func (p *spawned) close() {
	p.kill()
	<-p.done
	p.output.Close()
	p.stderr.Close()
	p.log.Close()
}

func (s *server) processRequest(req request) error {
	res := response{ID: req.ID}
	if req.Op == "spawn" {
		return s.spawn(req)
	}
	p := s.spawned[req.Target]
	if p == nil {
		return s.respond(res, fmt.Errorf("unknown process %d", req.Target))
	}
	if req.Op == "process-stop" {
		p.kill()
		return s.respond(res, nil)
	}
	if req.Op == "process-close" {
		delete(s.spawned, req.Target)
		p.close()
		return s.respond(res, nil)
	}
	// A blocked pipe must not hold up another request (especially Close).
	s.wg.Go(func() {
		var err error
		if req.Op == "process-write" {
			_, err = p.input.Write(req.Data)
		} else {
			res, err = p.read(req)
		}
		s.respond(res, err)
	})
	return nil
}

func (s *server) spawn(req request) error {
	res := response{ID: req.ID}
	if !filepath.IsLocal(req.Path) || filepath.Base(req.Path) != req.Path {
		return s.respond(res, errors.New("invalid stderr log name"))
	}
	res.Path = filepath.Join(s.state, "shell-output", req.Path)
	log, err := openShellLog(s.state, req.Path, os.O_APPEND)
	if err != nil {
		return s.respond(res, err)
	}
	p, err := startProcess(req, s.env, log)
	if err != nil {
		log.Close()
	} else {
		s.spawned[req.ID] = p
		s.wg.Go(func() { <-p.done; s.respond(response{Finished: req.ID}, nil) })
	}
	return s.respond(res, err)
}

func (p *spawned) read(req request) (response, error) {
	res := response{ID: req.ID}
	stderr := req.Op == "process-stderr"
	pipe := p.output
	if stderr {
		pipe = p.stderr
	}
	buf := make([]byte, min(max(req.Limit, 1), 64<<10))
	n, err := pipe.Read(buf)
	res.Data = buf[:n]
	if stderr && n > 0 {
		if _, writeErr := p.log.Write(res.Data); writeErr != nil {
			p.kill()
			return res, writeErr
		}
	}
	if errors.Is(err, io.EOF) {
		res.Done, err = true, nil
		if !stderr {
			<-p.done
			err = p.exit
		}
	}
	return res, err
}

type workerProcess struct {
	worker *Worker
	id     uint64
	close  func() error
}

// Spawn drains stderr with blocking requests until the job and its descendants exit.
// The worker appends each chunk to the log before delivering it to stderr.
// A worker that closes ends its processes itself and may take no more requests. Closing one of them then leaves it to
// that, and the worker's own Close tells how it went. A worker that died without being closed is an error here.
func (w *Worker) Spawn(argv []string, env map[string]string, logName string, stderr func([]byte)) (io.ReadWriteCloser, string, error) {
	res, err := w.call(request{Op: "spawn", Argv: argv, Path: logName, Command: Command{Env: env}})
	if err != nil {
		return nil, res.Path, err
	}
	p := &workerProcess{worker: w, id: res.ID}
	drained := make(chan error, 1)
	go func() {
		for {
			chunk, err := w.call(request{Op: "process-stderr", Target: p.id, Limit: 32 << 10})
			if len(chunk.Data) > 0 {
				stderr(chunk.Data)
			}
			if err != nil || chunk.Done {
				drained <- err
				return
			}
		}
	}()
	p.close = sync.OnceValue(func() error {
		_, stopErr := w.call(request{Op: "process-stop", Target: p.id})
		drainErr := <-drained
		_, err := w.call(request{Op: "process-close", Target: p.id})
		w.commandResult(p.id, &Result{}, true)
		select {
		case <-w.closing:
			return nil
		default:
			return errors.Join(stopErr, drainErr, err)
		}
	})
	return p, res.Path, nil
}

func (p *workerProcess) Read(b []byte) (int, error) {
	if len(b) == 0 {
		return 0, nil
	}
	res, err := p.worker.call(request{Op: "process-read", Target: p.id, Limit: int64(len(b))})
	if res.Done && err == nil {
		err = io.EOF
	}
	return copy(b, res.Data), err
}

func (p *workerProcess) Write(b []byte) (int, error) {
	_, err := p.worker.call(request{Op: "process-write", Target: p.id, Data: b})
	if err != nil {
		return 0, err
	}
	return len(b), nil
}

func (p *workerProcess) Close() error { return p.close() }

func (w *Worker) FormatOutput(data []byte) ([]byte, error) {
	res, err := w.call(request{Op: "format-output", Data: data})
	return res.Data, err
}
