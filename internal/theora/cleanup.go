package theora

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/browser"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

const cleanupCommand = "watch-console"

type cleanupProcess struct {
	cmd     *exec.Cmd
	life    *os.File
	ready   *os.File
	exited  chan struct{}
	exitErr error
	warning error
	clean   bool
}

func startWatcher(exe string) *cleanupProcess {
	p, err := launchWatcher(exe)
	if err != nil {
		return &cleanupProcess{warning: withoutWatcher(err)}
	}
	return p
}

func withoutWatcher(err error) error {
	return lang.Errorf("콘솔이 비정상으로 끝나면 남은 샌드박스는 다음에 켤 때 정리합니다 · 정리 프로세스 사용 불가: %w", err)
}

func startCleanupProcess(cmd *exec.Cmd) (*cleanupProcess, error) {
	// Wait runs concurrently with the final write. Give the console sole
	// ownership of the parent ends, including cancellation of the handshake.
	input, life, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer input.Close()
	ready, output, err := os.Pipe()
	if err != nil {
		return nil, errors.Join(err, life.Close())
	}
	defer output.Close()
	cmd.Stdin, cmd.Stdout = input, output
	if err := cmd.Start(); err != nil {
		return nil, errors.Join(err, life.Close(), ready.Close())
	}
	return &cleanupProcess{cmd: cmd, life: life, ready: ready, exited: make(chan struct{})}, nil
}

func (p *cleanupProcess) wait(ctx context.Context) error {
	stop := context.AfterFunc(ctx, func() { p.ready.Close() })
	defer func() {
		if stop() {
			p.ready.Close()
		}
	}()
	var b [1]byte
	_, err := io.ReadFull(p.ready, b[:])
	if err == nil && b[0] != 1 {
		msg, readErr := io.ReadAll(p.ready)
		return errors.Join(errors.New(string(b[:])+string(msg)), readErr)
	}
	return err
}

func (p *cleanupProcess) abortStartup() error {
	if p.life == nil {
		return nil
	}
	return errors.Join(p.ready.Close(), p.life.Close(), p.cmd.Wait())
}

func (p *cleanupProcess) stop(home string, wait bool) error {
	if p.life == nil {
		return nil
	}
	var failure error
	if p.clean {
		if _, err := p.life.Write([]byte{1}); err != nil {
			failure = lang.Errorf("정리 프로세스에 종료 알림 실패: %w", err)
		}
	}
	failure = errors.Join(failure, p.life.Close())
	if p.clean || wait {
		<-p.exited
		if p.exitErr != nil {
			failure = errors.Join(failure, lang.Errorf("정리 프로세스 종료 실패: %w", p.exitErr))
			if !p.clean {
				message, err := takeCleanupFailure(home)
				failure = errors.Join(failure, err)
				if message != "" {
					failure = errors.Join(failure, errors.New(message))
				}
			}
		}
	}
	return failure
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
func waitCleanupLock(ctx context.Context, home string) (*os.File, error) {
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
		return r.lock, r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func watcherWarning(output *consoleOutput, err error) {
	output.failureNotice(err)
}

// After readiness the console lock alone excludes a successor if this watcher dies.
func (a *consoleAPI) supervise(ctx context.Context, p *cleanupProcess, output *consoleOutput) {
	if p.warning != nil {
		watcherWarning(output, p.warning)
	}
	if p.cmd != nil {
		err := p.wait(ctx)
		go func() {
			p.exitErr = p.cmd.Wait()
			if err == nil && ctx.Err() == nil {
				cause := p.exitErr
				if cause == nil {
					cause = lang.Errorf("준비 후 예기치 않게 종료됨")
				}
				watcherWarning(output, withoutWatcher(cause))
			}
			close(p.exited)
		}()
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			a.startCleanup(ctx, output)
			select {
			case <-ctx.Done():
			case <-p.exited:
				if err := p.life.Close(); err != nil {
					watcherWarning(output, err)
				}
				p.life = nil
			}
			return
		}
		<-p.exited
		err = errors.Join(err, p.life.Close())
		p.life = nil
		watcherWarning(output, withoutWatcher(lang.Errorf("준비 통보 실패: %w", errors.Join(err, p.exitErr))))
	}
	lock, err := waitCleanupLock(ctx, a.home)
	if err != nil {
		if ctx.Err() == nil {
			err = lang.Errorf("샌드박스 정리 잠금 실패: %w", err)
			output.failureNotice(err)
			a.conversations.CleanupBlocked(err)
			a.settingsChanged()
		}
		return
	}
	defer lock.Close()
	a.startCleanup(ctx, output)
	<-ctx.Done()
}

func watchConsole(home, profile string) error {
	ignoreBrokenPipe()
	// Join the WAL while the console still has it open, even if we must
	// queue behind another sweep. On a forced Windows exit the last
	// shared-memory lock can disappear before the file mapping does.
	db, err := store.OpenExisting(home)
	if err == nil && db == nil {
		err = lang.Errorf("정리할 데이터베이스를 찾을 수 없음: %s", home)
	}
	if err != nil {
		fmt.Fprint(os.Stdout, err)
		return err
	}
	lock, err := cleanupLock(home)
	if err != nil {
		fmt.Fprint(os.Stdout, err)
		return errors.Join(err, db.Close())
	}
	defer lock.Close()
	// Even a broken ready pipe must lead to the EOF recovery below.
	os.Stdout.Write([]byte{1})
	var b [1]byte
	if _, err := io.ReadFull(os.Stdin, b[:]); err == nil && b[0] == 1 {
		return db.Close()
	}
	if err := errors.Join(recoverConsole(home, profile, db), db.Close()); err != nil {
		path := filepath.Join(home, "data", "cleanup-error.txt")
		return errors.Join(err, fileio.WriteFile(path, []byte(config.Language(home).Error(err)), 0600))
	}
	return nil
}

func recoverConsole(home, profile string, db *store.Store) error {
	ctx := context.Background()
	output := &consoleOutput{home: home, terminal: io.Discard, closing: true}
	e, err := conversation.New(ctx, conversation.Options{Home: home, Profile: profile, Store: db, Report: output.report})
	if err != nil {
		return err
	}
	sweepSession(ctx, e, nil)
	e.Close()
	err, _ = e.CleanupStatus()
	return errors.Join(err, output.closeError())
}

// The watcher leaves a report for the first receiver. A live console
// collecting the shutdown result and the next startup share this read.
func takeCleanupFailure(home string) (string, error) {
	path := filepath.Join(home, "data", "cleanup-error.txt")
	data, err := fileio.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return path + ": " + string(data), os.Remove(path)
}

func (a *consoleAPI) startCleanup(ctx context.Context, output *consoleOutput) {
	message, err := takeCleanupFailure(a.home)
	if message != "" {
		output.failureNotice(lang.Errorf("이전 콘솔 종료 후 정리 실패: %s", message))
	}
	sweepSession(ctx, a.conversations, err)
	if a.conversations.Cleaning() {
		return
	}
	if failure, _ := a.conversations.CleanupStatus(); failure != nil {
		output.failureNotice(lang.Errorf("지난 세션 정리 실패: %w", failure))
	}
	a.settingsChanged()
	// Startup no longer holds Task locks that automatic archiving treats as active runs.
	a.wg.Go(func() { a.daily(ctx) })
}

func sweepSession(ctx context.Context, e *conversation.Engine, other error) {
	home := e.Home
	browsers, err := config.BrowserProfiles(e.Profile)
	if err == nil {
		err = browser.Sweep(browsers)
	}
	e.Sweep(ctx, errors.Join(other, err, fileio.SweepHomeWrites(home),
		fileio.SweepWrites(filepath.Join(home, "data")), fileio.RemoveAll(filepath.Join(home, config.MCPTests)),
		fileio.RemoveAll(filepath.Join(home, config.SkillInstalls)), config.SweepSecrets(ctx, e.Profile)))
}
