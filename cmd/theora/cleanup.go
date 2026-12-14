package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/store"
)

const cleanupCommand = "watch-console"

type cleanupProcess struct {
	cmd   *exec.Cmd
	life  io.WriteCloser
	ready io.ReadCloser
	clean bool
}

func startWatcher(exe string) (*cleanupProcess, error) {
	cmd := exec.Command(exe, cleanupCommand)
	detachCleanup(cmd)
	life, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	ready, err := cmd.StdoutPipe()
	if err != nil {
		life.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &cleanupProcess{cmd: cmd, life: life, ready: ready}, nil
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
	if p.clean {
		if _, err := p.life.Write([]byte{1}); err != nil {
			fmt.Fprintln(os.Stderr, "정리 프로세스에 종료 알림 실패:", err)
		}
	}
	p.life.Close()
	if p.clean {
		if err := p.cmd.Wait(); err != nil {
			fmt.Fprintln(os.Stderr, "정리 프로세스 종료 실패:", err)
		}
	} else {
		p.ready.Close()
		p.cmd.Process.Release()
	}
}

// The watcher owns the lock from before the console's first sweep until
// after its last cleanup. A successor can listen but cannot sweep or launch
// a sandbox until its own watcher sends the ready byte.
func watchConsole(home, profile string) error {
	lock, err := os.OpenFile(filepath.Join(home, "data", "cleanup.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err == nil {
		defer lock.Close()
		err = lockBarrier(lock)
	}
	if err != nil {
		fmt.Fprint(os.Stdout, err)
		return err
	}
	// If the parent died while we were queued, its life pipe is at EOF.
	os.Stdout.Write([]byte{1})
	var b [1]byte
	if _, err := io.ReadFull(os.Stdin, b[:]); err == nil && b[0] == 1 {
		return nil
	}
	if err := recoverConsole(home, profile); err != nil {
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

func (a *consoleAPI) startCleanup(ctx context.Context, guard *cleanupProcess, stderr io.Writer) error {
	if err := guard.wait(ctx); err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return fmt.Errorf("정리 프로세스 준비 실패: %w", err)
	}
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
	return nil
}

func sweepSession(ctx context.Context, e *conversation.Engine, other error) {
	home := e.Home
	e.Sweep(ctx, errors.Join(other, fileio.SweepHomeWrites(home),
		fileio.SweepWrites(filepath.Join(home, "data")), fileio.RemoveAll(filepath.Join(home, mcpTestDir)),
		fileio.RemoveAll(filepath.Join(home, skillInstallDir)), config.SweepSecrets(ctx, e.Profile)))
}
