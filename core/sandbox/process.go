package sandbox

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"
)

type process struct {
	cmd            *exec.Cmd
	job            processGroup
	ctx            context.Context
	cancel         context.CancelFunc
	done           chan struct{}
	log            *os.File
	background     bool
	hint           string // accessed only when output is drained
	stall          time.Duration
	stdout, stderr shellOutput
	stopped        string
	err            error
}

func startShell(ctx context.Context, req request, defaults map[string]string, state string) (*process, error) {
	if req.Timeout < 0 || req.Stall < 0 {
		return nil, errors.New("negative shell timeout or stall")
	}
	cmd, err := shellCommand(req.Line)
	if err != nil {
		return nil, err
	}
	cmd.Dir = req.Dir
	cmd.Env, err = childEnv(defaults, req.Env)
	if err != nil {
		return nil, err
	}
	p := &process{cmd: cmd, background: req.Op == "background", done: make(chan struct{})}
	p.stdout = shellOutput{state: state, stem: fmt.Sprintf("%d-stdout", req.ID)}
	p.stderr = shellOutput{state: state, stem: fmt.Sprintf("%d-stderr", req.ID)}
	cmd.Stdout, cmd.Stderr = &p.stdout, &p.stderr
	if req.OutputFile != "" {
		p.log, err = os.OpenFile(req.OutputFile, os.O_WRONLY, 0)
		if err != nil {
			return nil, err
		}
		p.stdout.outputFile, p.stderr.outputFile = req.OutputFile, req.OutputFile
		cmd.Stdout = io.MultiWriter(p.log, &p.stdout)
		cmd.Stderr = io.MultiWriter(p.log, &p.stderr)
	}
	p.job, err = startJob(cmd)
	if err != nil {
		if p.log != nil {
			p.log.Close()
		}
		return nil, err
	}
	if req.Timeout > 0 {
		p.ctx, p.cancel = context.WithTimeout(ctx, req.Timeout)
	} else {
		p.ctx, p.cancel = context.WithCancel(ctx)
	}
	if !p.background {
		p.stall = cmp.Or(req.Stall, DefaultStall)
	}
	return p, nil
}

func (p *process) wait() {
	defer close(p.done)
	defer p.stdout.finish()
	defer p.stderr.finish()
	if p.log != nil {
		defer func() { p.err = errors.Join(p.err, p.log.Close()) }()
	}
	defer p.cancel()
	defer p.job.close()
	exited := make(chan error, 1)
	go func() { exited <- p.cmd.Wait() }()
	var tick <-chan time.Time
	if p.stall > 0 {
		tick = time.Tick(max(time.Millisecond, min(time.Second, p.stall/4)))
	}
	var last progress
	since := time.Now()
	for {
		select {
		case err := <-exited:
			if _, ok := errors.AsType[*exec.ExitError](err); !ok {
				p.err = err
			}
			return
		case <-p.ctx.Done():
			p.stopped = "canceled"
			if errors.Is(p.ctx.Err(), context.DeadlineExceeded) {
				p.stopped = "timeout"
			}
		case <-tick:
			now, err := p.job.sample(p.stdout.count() + p.stderr.count())
			if err != nil {
				p.err = fmt.Errorf("job accounting: %w", err)
			} else if now != last {
				last, since = now, time.Now()
				continue
			} else if time.Since(since) < p.stall {
				continue
			} else {
				p.stopped = "stalled"
			}
		}
		p.err = errors.Join(p.err, p.job.kill())
		<-exited
		return
	}
}

func (p *process) status() (response, error) {
	r := response{Result: Result{Exit: -1}}
	var err error
	select {
	case <-p.done:
		r.Done, r.Exit, r.Stopped, err = true, p.cmd.ProcessState.ExitCode(), p.stopped, p.err
	default:
	}
	return r, err
}

func (p *process) output() (response, error) {
	r, err := p.status()
	var a, b bool
	r.Stdout, a = p.stdout.drain().excerpt("")
	stderr := p.stderr.drain()
	r.Stderr, b = stderr.excerpt("")
	if !r.Done || r.Exit != 0 {
		p.hint = cmp.Or(networkHint(string(r.Stdout)+"\n"+string(r.Stderr)), p.hint)
	}
	if r.Done && r.Exit != 0 && p.hint != "" {
		r.Stderr, b = stderr.excerpt("\n" + p.hint + "\n")
	}
	r.Truncated = a || b
	return r, err
}
