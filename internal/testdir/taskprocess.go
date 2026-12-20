package testdir

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/core/taskloop"
)

// AddTask returns the task number printed by the task add command.
func AddTask(t *testing.T, cmd *exec.Cmd) string {
	t.Helper()
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("task add: %s: %v", out, err)
	}
	for word := range strings.FieldsSeq(string(out)) {
		if strings.HasPrefix(word, "T-") {
			return word
		}
	}
	t.Fatalf("no task number in %q", out)
	return ""
}

// RunTask gives each invocation its own process, including retries of the same Task.
// Closing stdin requests a normal stop so the child can save its interrupted work.
func RunTask(ctx context.Context, id, server string, opts taskloop.Options) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	mode := "srt"
	if opts.StartWorker != nil {
		mode = "host"
	}
	cmd := exec.Command(os.Args[0], "fixture-run", id, server, opts.WorkerExe, mode)
	cmd.Env = append(os.Environ(), "THEORA_HOME="+opts.Home, "HOME="+opts.Profile, "USERPROFILE="+opts.Profile)
	tree, err := prepareTaskTree(cmd)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, tree.close()) }()
	return runTaskProcess(ctx, cmd, tree, opts.Progress)
}

// Own the pipes separately from Cmd.Wait. Even after the root exits, a
// descendant may still hold a writer open, including during cancellation.
func runTaskProcess(ctx context.Context, cmd *exec.Cmd, tree *taskTree, progress io.Writer) error {
	out, w, err := os.Pipe()
	if err != nil {
		return err
	}
	defer out.Close()
	diag, e, err := os.Pipe()
	if err != nil {
		return errors.Join(err, w.Close())
	}
	defer diag.Close()
	cmd.Stdout, cmd.Stderr = w, e
	in, err := cmd.StdinPipe()
	if err != nil {
		return errors.Join(err, w.Close(), e.Close())
	}
	if err := cmd.Start(); err != nil {
		return errors.Join(err, w.Close(), e.Close())
	}
	startErr := errors.Join(w.Close(), e.Close(), tree.attach(cmd.Process))
	// The child cannot start any workers until it belongs to the tree.
	if startErr == nil {
		_, startErr = in.Write([]byte{1})
	}
	activity := make(OutputActivity, 1)
	var detail bytes.Buffer
	copies := make(chan error, 2)
	copyOutput := func(dst io.Writer, src *os.File) {
		_, err := io.Copy(io.MultiWriter(dst, activity), src)
		copies <- err
	}
	go copyOutput(progress, out)
	go copyOutput(&detail, diag)
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()

	var exitErr error
	if startErr == nil {
		select {
		case exitErr = <-exited:
			exited = nil
		case <-ctx.Done():
			if err := in.Close(); !errors.Is(err, os.ErrClosed) {
				startErr = err
			}
		}
	}
	// A failed attach leaves the child parked on stdin outside the job.
	if startErr != nil {
		startErr = errors.Join(startErr, cmd.Process.Kill())
	}
	joinErr := joinTask(tree, cmd.Process.Pid, activity, exited, &exitErr, copies, out, diag)
	if err := errors.Join(startErr, joinErr); err != nil {
		return err
	}
	if exitErr != nil {
		if exit, ok := errors.AsType[*exec.ExitError](exitErr); ok && exit.ExitCode() == 3 {
			exitErr = context.Canceled
		}
		return fmt.Errorf("%w: %s", exitErr, detail.String())
	}
	return ctx.Err()
}

func joinTask(tree *taskTree, pid int, activity OutputActivity, exited <-chan error, exitErr *error, copies <-chan error, out, diag *os.File) error {
	ctx, cancel := IdleContext(context.Background(), activity, 30*time.Second, tree.activity)
	defer cancel()
	var result error
	for pending := 2; pending > 0 || exited != nil; {
		select {
		case *exitErr = <-exited:
			exited = nil
		case err := <-copies:
			pending--
			result = errors.Join(result, err)
		case <-ctx.Done():
			result = errors.Join(result, fmt.Errorf("Task PID %d waiting for exit and output: %w", pid, context.Cause(ctx)), tree.kill(), out.Close(), diag.Close())
			for ; pending > 0; pending-- {
				if err := <-copies; !errors.Is(err, os.ErrClosed) {
					result = errors.Join(result, err)
				}
			}
			if exited != nil {
				if err := waitKilled(exited); err != nil {
					result = errors.Join(result, fmt.Errorf("reaping Task PID %d: %w", pid, err))
				}
			}
			return result
		}
	}
	return result
}

// Once the process tree is gone and the pipes are closed, the only
// remaining progress is Wait returning. An exit error is expected here.
func waitKilled(done <-chan error) error {
	ctx, cancel := IdleContext[struct{}](context.Background(), nil, 30*time.Second, nil)
	defer cancel()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}

// Killing a tree initiates exit. Wait for the last descendant to release its files.
func waitTaskTree(empty func() (bool, error), activity func() (uint64, error)) error {
	ctx, cancel := IdleContext[struct{}](context.Background(), nil, 30*time.Second, activity)
	defer cancel()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		if done, err := empty(); done || err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for Task descendants: %w", context.Cause(ctx))
		case <-ticker.C:
		}
	}
}

// TaskMain handles the single-run invocation before TestMain prepares shared fixtures.
func TaskMain() {
	if len(os.Args) != 6 || os.Args[1] != "fixture-run" {
		return
	}
	if err := runChild(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		if errors.Is(err, context.Canceled) {
			os.Exit(3)
		}
		os.Exit(1)
	}
	os.Exit(0)
}

func runChild() (err error) {
	var start [1]byte
	if _, err := io.ReadFull(os.Stdin, start[:]); err != nil {
		return err
	}
	client, err := ModelClient(os.Args[3])
	if err != nil {
		return err
	}
	home := os.Getenv("THEORA_HOME")
	db, err := store.OpenExisting(home)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	opts := taskloop.Options{Home: home, Profile: os.Getenv("HOME"), WorkerExe: os.Args[4], Store: db, Client: client, Progress: os.Stdout}
	if os.Args[5] == "host" {
		opts.StartWorker = HostWorker
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		var b [1]byte
		os.Stdin.Read(b[:])
		cancel()
	}()
	return taskloop.Run(ctx, os.Args[2], opts)
}
