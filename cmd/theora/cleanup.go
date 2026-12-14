package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/store"
)

const cleanupCommand = "watch-console"

type cleanupProcess struct {
	cmd          *exec.Cmd
	life         io.WriteCloser
	ready        io.ReadCloser
	workers      sandbox.WorkerGroup
	closeWorkers func() error
	exited       chan struct{}
	exitErr      error
	lock         *os.File
	warning      error
	clean        bool
}

func startWatcher(exe string) *cleanupProcess {
	p, err := launchWatcher(exe, true)
	if err == nil {
		return p
	}
	if separationDenied(err) {
		second, failure := launchWatcher(exe, false)
		if failure == nil {
			second.warning = separationWarning(err)
			return second
		}
		err = errors.Join(err, failure)
	}
	return &cleanupProcess{warning: withoutWatcher(err)}
}

func withoutWatcher(err error) error {
	return fmt.Errorf("콘솔이 비정상으로 끝나면 남은 샌드박스는 다음에 켤 때 정리합니다 · 정리 프로세스 사용 불가: %w", err)
}

func launchWatcher(exe string, detached bool) (*cleanupProcess, error) {
	cmd := exec.Command(exe, cleanupCommand)
	life, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	ready, err := cmd.StdoutPipe()
	if err != nil {
		life.Close()
		return nil, err
	}
	p := &cleanupProcess{cmd: cmd, life: life, ready: ready, exited: make(chan struct{})}
	if err := p.start(detached); err != nil {
		life.Close()
		ready.Close()
		return nil, err
	}
	return p, nil
}

func (p *cleanupProcess) wait(ctx context.Context) error {
	stop := context.AfterFunc(ctx, func() { p.ready.Close() })
	defer stop()
	var b [1]byte
	_, err := io.ReadFull(p.ready, b[:])
	if err == nil && b[0] != 1 {
		msg, readErr := io.ReadAll(p.ready)
		return errors.Join(errors.New(string(b[:])+string(msg)), readErr)
	}
	return err
}

func (p *cleanupProcess) stop() {
	if p.lock != nil {
		p.lock.Close()
	}
	if p.cmd == nil {
		return
	}
	if err := p.closeWorkers(); err != nil {
		fmt.Fprintln(os.Stderr, "워커 종료 감시 해제 실패:", err)
	}
	if p.life == nil {
		return
	}
	if p.clean {
		if _, err := p.life.Write([]byte{1}); err != nil {
			fmt.Fprintln(os.Stderr, "정리 프로세스에 종료 알림 실패:", err)
		}
	}
	p.life.Close()
	if p.clean {
		<-p.exited
		if p.exitErr != nil {
			fmt.Fprintln(os.Stderr, "정리 프로세스 종료 실패:", p.exitErr)
		}
	}
}

// The same barrier is held by the watcher or, without one, the console.
func cleanupLock(home string) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(home, "data", "cleanup.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = lockBarrier(f); err != nil {
		return nil, errors.Join(err, f.Close())
	}
	return f, nil
}

// Acquire asynchronously so closing a console queued behind another sweep
// never depends on the earlier process finishing.
func (p *cleanupProcess) takeOver(ctx context.Context, home string) error {
	type result struct {
		lock *os.File
		err  error
	}
	done := make(chan result)
	go func() {
		f, err := cleanupLock(home)
		select {
		case done <- result{f, err}:
		case <-ctx.Done():
			if f != nil {
				f.Close()
			}
		}
	}()
	select {
	case r := <-done:
		p.lock = r.lock
		return r.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (a *consoleAPI) watcherWarning(stderr io.Writer, err error) {
	fmt.Fprintln(stderr, err)
	a.mu.Lock()
	a.watchErr = err
	a.mu.Unlock()
	a.settingsChanged()
}

// Read the handshake before Wait closes the command's pipes. Once ready,
// observe exit even while the startup sweep is blocked on another resource.
func (a *consoleAPI) supervise(ctx context.Context, p *cleanupProcess, stderr io.Writer) {
	if p.warning != nil {
		a.watcherWarning(stderr, p.warning)
	}
	if p.cmd != nil {
		err := p.wait(ctx)
		go func() { p.exitErr = p.cmd.Wait(); close(p.exited) }()
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			done := make(chan struct{})
			go func() { defer close(done); a.monitorWatcher(ctx, p, stderr) }()
			a.startCleanup(ctx, stderr)
			<-done
			return
		}
		<-p.exited
		p.life.Close()
		p.life = nil
		a.watcherWarning(stderr, withoutWatcher(fmt.Errorf("준비 통보 실패: %w", errors.Join(err, p.exitErr))))
	}
	if err := p.takeOver(ctx, a.home); err != nil {
		if ctx.Err() == nil {
			err = fmt.Errorf("샌드박스 정리 잠금 실패: %w", err)
			fmt.Fprintln(stderr, err)
			a.conversations.CleanupBlocked(err)
			a.settingsChanged()
		}
		return
	}
	a.startCleanup(ctx, stderr)
}

func (a *consoleAPI) monitorWatcher(ctx context.Context, p *cleanupProcess, stderr io.Writer) {
	select {
	case <-ctx.Done():
		return
	case <-p.exited:
	}
	if ctx.Err() != nil {
		return
	}
	p.life.Close()
	p.life = nil
	err := p.exitErr
	if err == nil {
		err = errors.New("준비 후 예기치 않게 종료됨")
	}
	a.watcherWarning(stderr, withoutWatcher(err))
	// The console still owns console.lock. No successor can have started
	// between the watcher's death and this reacquisition.
	if failure := p.takeOver(ctx, a.home); failure != nil && ctx.Err() == nil {
		a.watcherWarning(stderr, withoutWatcher(errors.Join(err, failure)))
	}
}

func watchConsole(home, profile string, args []string) error {
	if len(args) != 1 {
		return os.ErrInvalid
	}
	handle, err := strconv.ParseUint(args[0], 10, 64)
	if err != nil {
		return err
	}
	waitWorkers := prepareWatcher(uintptr(handle))
	lock, err := cleanupLock(home)
	if err != nil {
		fmt.Fprint(os.Stdout, err)
		return err
	}
	defer lock.Close()
	// Even a broken ready pipe must lead to the EOF recovery below.
	os.Stdout.Write([]byte{1})
	var b [1]byte
	if _, err := io.ReadFull(os.Stdin, b[:]); err == nil && b[0] == 1 {
		return nil
	}
	settings, settingsErr := config.ReadSettings(home, sandbox.DefaultStall)
	stall := settings.Stall
	if settingsErr != nil {
		stall = sandbox.DefaultStall
	}
	err = waitWorkers(stall)
	if err == nil {
		err = recoverConsole(home, profile)
	}
	if err != nil {
		path := filepath.Join(home, "data", "cleanup-error.txt")
		return errors.Join(err, fileio.WriteFile(path, []byte(err.Error()), 0600))
	}
	return nil
}

func recoverConsole(home, profile string) (err error) {
	db, err := store.OpenExisting(home)
	if err != nil || db == nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	ctx := context.Background()
	e, err := conversation.New(ctx, conversation.Options{Home: home, Profile: profile, Store: db})
	if err != nil {
		return err
	}
	defer e.Close()
	sweepSession(ctx, e, nil)
	err, _ = e.CleanupStatus()
	return err
}

func (a *consoleAPI) startCleanup(ctx context.Context, stderr io.Writer) {
	path := filepath.Join(a.home, "data", "cleanup-error.txt")
	data, err := fileio.ReadFile(path)
	if err == nil {
		previous := fmt.Errorf("이전 콘솔 종료 후 정리 실패: %s", data)
		fmt.Fprintln(stderr, previous)
		a.mu.Lock()
		a.previousCleanup = previous
		a.mu.Unlock()
		a.settingsChanged()
		err = os.Remove(path)
	} else if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	sweepSession(ctx, a.conversations, err)
	a.mu.Lock()
	a.previousCleanup = nil
	a.mu.Unlock()
	if failure, _ := a.conversations.CleanupStatus(); failure != nil {
		fmt.Fprintln(stderr, "지난 세션 정리 실패:", failure)
	}
	a.settingsChanged()
}

// Include both active requests and failed removals in the shutdown decision.
func (a *consoleAPI) endTemporary(path string) error {
	if err := fileio.RemoveAll(path); err != nil {
		return err
	}
	a.temporary.Add(-1)
	return nil
}

func sweepSession(ctx context.Context, e *conversation.Engine, other error) {
	home := e.Home
	e.Sweep(ctx, errors.Join(other, fileio.SweepHomeWrites(home),
		fileio.SweepWrites(filepath.Join(home, "data")), fileio.RemoveAll(filepath.Join(home, mcpTestDir)),
		fileio.RemoveAll(filepath.Join(home, skillInstallDir)), config.SweepSecrets(ctx, e.Profile)))
}
