package theora

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/store"
)

const cleanupCommand = "watch-console"

type cleanupProcess struct {
	cmd     *exec.Cmd
	life    io.WriteCloser
	ready   io.ReadCloser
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
	return fmt.Errorf("콘솔이 비정상으로 끝나면 남은 샌드박스는 다음에 켤 때 정리합니다 · 정리 프로세스 사용 불가: %w", err)
}

func startCleanupProcess(cmd *exec.Cmd) (*cleanupProcess, error) {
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
	if err := cmd.Start(); err != nil {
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

func (p *cleanupProcess) stop(output io.Writer) {
	if p.life == nil {
		return // No watcher was started, or it has already exited.
	}
	if p.clean {
		if _, err := p.life.Write([]byte{1}); err != nil {
			fmt.Fprintln(output, "정리 프로세스에 종료 알림 실패:", err)
		}
	}
	p.life.Close()
	if p.clean {
		<-p.exited
		if p.exitErr != nil {
			fmt.Fprintln(output, "정리 프로세스 종료 실패:", p.exitErr)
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

func watcherWarning(stderr io.Writer, err error) {
	fmt.Fprintln(stderr, strings.Join(strings.Fields(err.Error()), " "))
}

// Read the handshake before Wait closes the pipes. After readiness the
// console lock alone excludes a successor if this watcher dies.
func (a *consoleAPI) supervise(ctx context.Context, p *cleanupProcess, stderr io.Writer) {
	if p.warning != nil {
		watcherWarning(stderr, p.warning)
	}
	if p.cmd != nil {
		err := p.wait(ctx)
		go func() {
			p.exitErr = p.cmd.Wait()
			if err == nil && ctx.Err() == nil {
				cause := p.exitErr
				if cause == nil {
					cause = errors.New("준비 후 예기치 않게 종료됨")
				}
				watcherWarning(stderr, withoutWatcher(cause))
			}
			close(p.exited)
		}()
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			a.startCleanup(ctx, stderr)
			select {
			case <-ctx.Done():
			case <-p.exited:
				p.life = nil
			}
			return
		}
		<-p.exited
		p.life = nil
		watcherWarning(stderr, withoutWatcher(fmt.Errorf("준비 통보 실패: %w", errors.Join(err, p.exitErr))))
	}
	lock, err := waitCleanupLock(ctx, a.home)
	if err != nil {
		if ctx.Err() == nil {
			err = fmt.Errorf("샌드박스 정리 잠금 실패: %w", err)
			fmt.Fprintln(stderr, err)
			a.conversations.CleanupBlocked(err)
			a.settingsChanged()
		}
		return
	}
	defer lock.Close()
	a.startCleanup(ctx, stderr)
	<-ctx.Done()
}

func watchConsole(home, profile string) error {
	prepareWatcher()
	// Join the WAL while the console still has it open, even if we must
	// queue behind another sweep. On a forced Windows exit the last
	// shared-memory lock can disappear before the file mapping does.
	db, err := store.OpenExisting(home)
	if err == nil && db == nil {
		err = fmt.Errorf("정리할 데이터베이스를 찾을 수 없음: %s", home)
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
		return errors.Join(err, fileio.WriteFile(path, []byte(err.Error()), 0600))
	}
	return nil
}

func recoverConsole(home, profile string, db *store.Store) error {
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
		fmt.Fprintf(stderr, "이전 콘솔 종료 후 정리 실패: %s\n", data)
		err = os.Remove(path)
	} else if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	sweepSession(ctx, a.conversations, err)
	if failure, _ := a.conversations.CleanupStatus(); failure != nil {
		fmt.Fprintln(stderr, "지난 세션 정리 실패:", failure)
	} else {
		fmt.Fprintln(stderr, "지난 세션의 샌드박스 정리 끝")
	}
	a.settingsChanged()
	// Startup no longer holds Task locks that automatic archiving treats as active runs.
	a.wg.Go(func() { a.daily(ctx) })
}

func sweepSession(ctx context.Context, e *conversation.Engine, other error) {
	home := e.Home
	e.Sweep(ctx, errors.Join(other, fileio.SweepHomeWrites(home),
		fileio.SweepWrites(filepath.Join(home, "data")), fileio.RemoveAll(filepath.Join(home, mcpTestDir)),
		fileio.RemoveAll(filepath.Join(home, skillInstallDir)), config.SweepSecrets(ctx, e.Profile)))
}
