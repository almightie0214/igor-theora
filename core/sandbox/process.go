package sandbox

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
)

type process struct {
	dir            string
	exit           int
	job            *runningJob
	ctx            context.Context
	cancel         context.CancelFunc
	done           chan struct{}
	log            *os.File
	mu             sync.Mutex
	background     bool // guarded by mu: a foreground command can become one
	stall          time.Duration
	stdout, stderr shellOutput
	stopped        string
	note           string
	err            error
}

// A child may inherit an output stream on either platform. Closing the job
// ends the command's process group; a child that left the group keeps running.
func leftOutputNote() string {
	return lang.Say("알림: 명령은 끝났지만 출력을 쥔 자식 프로세스가 남아 그 뒤의 출력은 받지 않았고, 명령의 프로세스 그룹에 남은 프로세스는 끝냈다. 계속 돌릴 프로그램은 `&`를 붙이지 말고 background 인자로 실행한다.")
}

// printer passes output on as it is written.
type printer func([]byte)

func (f printer) Write(p []byte) (int, error) { f(p); return len(p), nil }

// startShell starts a command. printed, when set, also receives its output, both streams as they are written.
func startShell(ctx context.Context, req request, defaults map[string]string, state string, printed io.Writer) (*process, error) {
	if req.Timeout < 0 || req.Stall < 0 {
		return nil, lang.Errorf("negative shell timeout or stall")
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
	p := &process{dir: req.Dir, background: req.Op == "background", done: make(chan struct{})}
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
	if printed != nil {
		cmd.Stdout, cmd.Stderr = io.MultiWriter(cmd.Stdout, printed), io.MultiWriter(cmd.Stderr, printed)
	}
	p.job, err = startShellJob(cmd, req.Stdin)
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
	p.stall = cmp.Or(req.Stall, DefaultStall)
	return p, nil
}

func startShellJob(cmd *exec.Cmd, stdin string) (*runningJob, error) {
	if stdin == "" {
		return startJob(cmd, false)
	}
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd.Stdin = r
	job, err := startJob(cmd, false)
	r.Close()
	if err != nil {
		w.Close()
		return nil, err
	}
	go func() {
		_, _ = io.WriteString(w, stdin)
		w.Close()
	}()
	return job, nil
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
	exited := make(chan shellExit, 1)
	go func() {
		exit, err := p.job.wait()
		exited <- shellExit{exit, err}
	}()
	a := activity{command: true, since: time.Now(), limit: p.stall}
	var tick <-chan time.Time
	if !p.inBackground() {
		tick = time.Tick(a.interval())
	}
	for {
		select {
		case end := <-exited:
			p.exit = end.exit
			err := end.err
			if errors.Is(err, exec.ErrWaitDelay) {
				// The command exited successfully; a child it started still held its output.
				p.note = leftOutputNote()
			} else if _, ok := errors.AsType[*exec.ExitError](err); !ok {
				p.err = err
			}
			return
		case <-p.ctx.Done():
			p.stopped = "canceled"
			if errors.Is(p.ctx.Err(), context.DeadlineExceeded) {
				p.stopped = "timeout"
			}
		case <-tick:
			if p.inBackground() {
				tick = nil
				continue
			}
			stalled, err := a.stalled(p.job.processGroup, p.stdout.count()+p.stderr.count())
			if err != nil {
				p.err = err
			} else if !stalled {
				continue
			} else {
				p.stopped = "stalled"
			}
		}
		// Stop waits for the group, never for a detached writer to go quiet.
		note, err := p.job.stop()
		p.note = note
		if err != nil {
			p.job.streams.closeReaders()
			p.err = errors.Join(p.err, lang.Errorf("프로세스 종료 실패 (PID %d · 작업 폴더 %s): %w", p.job.pid, p.dir, err))
			return
		}
		p.exit = (<-exited).exit
		return
	}
}

type shellExit struct {
	exit int
	err  error
}

func (p *process) inBackground() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.background
}

func (p *process) status() (response, error) {
	var r response
	var err error
	select {
	case <-p.done:
		r.Done, r.Exit, r.Stopped, r.Note, err = true, p.exit, p.stopped, p.note, p.err
	default:
	}
	return r, err
}

func (p *process) output() (response, error) {
	r, err := p.status()
	var a, b bool
	r.Stdout, a = p.stdout.drain().excerpt()
	r.Stderr, b = p.stderr.drain().excerpt()
	r.Truncated = a || b
	return r, err
}
