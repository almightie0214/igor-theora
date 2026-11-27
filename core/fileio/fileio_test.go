package fileio

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"
)

func TestFileReplace(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"retry", checkRetry},
		{"classification", checkClassification},
		{"open_handle", checkOpenHandle},
		{"preservation", checkPreservation},
		{"publish_once", checkPublishOnce},
		{"cleanup_result", checkCleanupResult},
	} {
		t.Run(tc.name, tc.run)
	}
}

func checkRetry(t *testing.T) {
	conflict := errors.New("handle conflict")
	last := fmt.Errorf("last operation: %w", conflict)
	other := errors.New("other")
	for _, tc := range []struct {
		name   string
		errors []error
		calls  int
		want   error
	}{
		{"recovered", []error{conflict, nil}, 2, nil},
		{"exhausted", []error{conflict, last}, 9, last},
		{"other", []error{other}, 1, other},
		{"missing", []error{fmt.Errorf("read: %w", os.ErrNotExist)}, 1, os.ErrNotExist},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls, waits := 0, 0
			var total, previous time.Duration
			err := retry(func() error {
				err := tc.errors[min(calls, len(tc.errors)-1)]
				calls++
				return err
			}, func(delay time.Duration) {
				if delay < previous || delay <= 0 {
					t.Errorf("delay = %v after %v", delay, previous)
				}
				previous = delay
				total += delay
				waits++
			}, func(err error) bool { return errors.Is(err, conflict) })
			if !errors.Is(err, tc.want) || calls != tc.calls || waits != calls-1 {
				t.Fatalf("error=%v calls=%d waits=%d; want %v, %d calls", err, calls, waits, tc.want, tc.calls)
			}
			if tc.name == "exhausted" && (err != last || total > 2*time.Second) {
				t.Fatalf("last error=%v total wait=%v", err, total)
			}
		})
	}
}

func checkClassification(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		win  bool
	}{
		{"access", syscall.Errno(5), true},
		{"sharing", syscall.Errno(32), true},
		{"wrapped", &os.PathError{Op: "rename", Path: "target", Err: syscall.Errno(32)}, true},
		{"missing", os.ErrNotExist, false},
		{"other", syscall.Errno(87), false},
		{"nil", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, want := transientError(tc.err), tc.win && runtime.GOOS == "windows"; got != want {
				t.Fatalf("transientError(%v)=%v; want %v", tc.err, got, want)
			}
		})
	}
}

func checkOpenHandle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state")
	if err := WriteFile(path, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	waits := 0
	err = writeFile(path, []byte("new"), 0600, func(oldpath, newpath string) error {
		return retry(func() error { return os.Rename(oldpath, newpath) }, func(time.Duration) {
			waits++
			if err := f.Close(); err != nil {
				t.Errorf("close held handle: %v", err)
			}
		}, transientError)
	})
	wantWaits := 0
	if runtime.GOOS == "windows" {
		wantWaits = 1
	}
	if err != nil || waits != wantWaits {
		t.Fatalf("replace error=%v waits=%d; want %d waits", err, waits, wantWaits)
	}
	checkContents(t, path, "new")
}

func checkPreservation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state")
	if err := WriteFile(path, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	failure := errors.New("rename denied")
	calls := 0
	err := writeFile(path, []byte("new"), 0600, func(oldpath, newpath string) error {
		return retry(func() error {
			calls++
			data, err := os.ReadFile(oldpath)
			if err != nil || string(data) != "new" || newpath != path {
				return fmt.Errorf("staged contents=%q, target=%q: %w", data, newpath, err)
			}
			return failure
		}, func(time.Duration) {}, func(err error) bool { return errors.Is(err, failure) })
	})
	if !errors.Is(err, failure) || calls != 9 {
		t.Fatalf("error=%v calls=%d", err, calls)
	}
	checkContents(t, path, "old")
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "state" {
		t.Fatalf("remaining entries=%v error=%v", entries, err)
	}
}

func checkPublishOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "contract")
	if err := PublishFile(path, []byte("first"), 0600); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := PublishFile(path, []byte("second"), 0600); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(path)
	if err != nil || !os.SameFile(before, after) {
		t.Fatalf("existing file replaced: %v", err)
	}
	checkContents(t, path, "first")
	if err := PublishFile(filepath.Join(filepath.Dir(path), "another"), []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 2 {
		t.Fatalf("remaining entries=%v error=%v", entries, err)
	}
}

func checkCleanupResult(t *testing.T) {
	failure := errors.New("publication failed")
	for _, publicationErr := range []error{nil, failure} {
		name := "success"
		if publicationErr != nil {
			name = "failure"
		}
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "contract")
			err := writeFile(path, []byte("complete"), 0600, func(temp, target string) error {
				if publicationErr == nil {
					if err := os.Link(temp, target); err != nil {
						return err
					}
				}
				// A nonempty directory forces cleanup failure on every OS without a held handle.
				if err := os.Remove(temp); err != nil {
					return err
				}
				if err := os.Mkdir(temp, 0700); err != nil {
					return err
				}
				if err := os.WriteFile(filepath.Join(temp, "held"), nil, 0600); err != nil {
					return err
				}
				return publicationErr
			})
			if publicationErr == nil {
				if err != nil {
					t.Fatalf("successful publication changed by cleanup: %v", err)
				}
				checkContents(t, path, "complete")
			} else {
				var cleanup *os.PathError
				if !errors.Is(err, failure) || !errors.As(err, &cleanup) || cleanup.Op != "remove" {
					t.Fatalf("publication and cleanup errors not preserved: %v", err)
				}
			}
		})
	}
}

func checkContents(t *testing.T, path, want string) {
	t.Helper()
	data, err := ReadFile(path)
	if err != nil || string(data) != want {
		t.Fatalf("contents=%q error=%v; want %q", data, err, want)
	}
}

func TestDirLinkAndLock(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"try_lock", checkTryLockFile},
		{"handle_close_releases_lock", checkHandleCloseReleasesLock},
		{"lock_wait_and_cancel", checkLockWaitAndCancel},
		{"dir_link_lifecycle", checkDirLinkLifecycle},
		{"dir_link_errors", checkDirLinkErrors},
	} {
		t.Run(tc.name, tc.run)
	}
}

func lockTestContext(t *testing.T) (context.Context, context.CancelFunc) {
	t.Helper()
	if deadline, ok := t.Deadline(); ok {
		deadline = deadline.Add(-time.Until(deadline) / 10)
		return context.WithDeadline(context.Background(), deadline)
	}
	return context.WithCancel(context.Background())
}

type lockWaitContext struct {
	context.Context
	waiting chan struct{}
}

func (c lockWaitContext) Done() <-chan struct{} {
	select {
	case c.waiting <- struct{}{}:
	default:
	}
	return c.Context.Done()
}

func checkTryLockFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "cache.lock")
	release, acquired, err := TryLockFile(path)
	if err != nil || !acquired || release == nil {
		t.Fatalf("first lock: acquired=%v release=%v err=%v", acquired, release != nil, err)
	}
	if other, acq, err := TryLockFile(path); err != nil || acq {
		if other != nil {
			_ = other()
		}
		t.Fatalf("contended lock: acquired=%v err=%v", acq, err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	reacquired, acquired, err := TryLockFile(path)
	if err != nil || !acquired {
		t.Fatalf("reacquire lock: acquired=%v err=%v", acquired, err)
	}
	if err := reacquired(); err != nil {
		t.Fatal(err)
	}
	checkInvalidLockPaths(t, dir)
}

func checkInvalidLockPaths(t *testing.T, dir string) {
	t.Helper()
	file := filepath.Join(dir, "regular")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{filepath.Join(file, "child.lock"), dir} {
		rel, acq, err := TryLockFile(bad)
		if rel != nil {
			_ = rel()
		}
		if err == nil || acq || rel != nil {
			t.Fatalf("invalid lock path %s: acquired=%v release=%v err=%v", bad, acq, rel != nil, err)
		}
	}
}

func checkHandleCloseReleasesLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "owner.lock")
	held, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	acquired, err := tryLockFile(held)
	if err != nil || !acquired {
		held.Close()
		t.Fatalf("direct lock: acquired=%v err=%v", acquired, err)
	}
	rel, acquired, err := TryLockFile(path)
	if rel != nil {
		defer rel()
	}
	if err != nil || acquired {
		held.Close()
		t.Fatalf("contended lock: acquired=%v err=%v", acquired, err)
	}
	if err := held.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("lock file missing after close: %v", err)
	}
	rel, acquired, err = TryLockFile(path)
	if err != nil || !acquired {
		t.Fatalf("reacquire after handle close: acquired=%v err=%v", acquired, err)
	}
	if err := rel(); err != nil {
		t.Fatal(err)
	}
}

func checkLockWaitAndCancel(t *testing.T) {
	ctx, cancel := lockTestContext(t)
	defer cancel()
	path := filepath.Join(t.TempDir(), "shared.lock")
	hold, acquired, err := TryLockFile(path)
	if err != nil || !acquired {
		t.Fatalf("hold lock: acquired=%v err=%v", acquired, err)
	}
	t.Run("cancel_while_waiting", func(t *testing.T) {
		waitCtx, stop := context.WithCancel(ctx)
		defer stop()
		waiting := make(chan struct{}, 1)
		done := make(chan error, 1)
		go func() {
			rel, err := LockFile(lockWaitContext{waitCtx, waiting}, path)
			if rel != nil {
				_ = rel()
			}
			done <- err
		}()
		select {
		case <-waiting:
		case err := <-done:
			t.Fatalf("ended before waiting: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		stop()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("want context.Canceled, got %v", err)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	})
	t.Run("acquire_after_release", func(t *testing.T) {
		waiting := make(chan struct{}, 1)
		type reply struct {
			release func() error
			err     error
		}
		done := make(chan reply, 1)
		go func() {
			rel, err := LockFile(lockWaitContext{ctx, waiting}, path)
			done <- reply{rel, err}
		}()
		select {
		case <-waiting:
		case res := <-done:
			if res.release != nil {
				_ = res.release()
			}
			t.Fatalf("acquired while held: %v", res.err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		if err := hold(); err != nil {
			t.Fatal(err)
		}
		select {
		case res := <-done:
			if res.err != nil || res.release == nil {
				t.Fatalf("waiter failed after release: %v", res.err)
			}
			if err := res.release(); err != nil {
				t.Fatal(err)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	})
}

func checkDirLinkLifecycle(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "cache", "out", "deps")
	if err := os.MkdirAll(filepath.Join(target, "nested"), 0755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(target, "nested", "data.txt")
	if err := os.WriteFile(marker, []byte("cached-payload"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "work", "sub", "deps")
	if ok, err := IsDirLink(target); err != nil || ok {
		t.Fatalf("real dir IsDirLink = %v, %v", ok, err)
	}
	if ok, err := IsDirLink(link); err != nil || ok {
		t.Fatalf("missing path IsDirLink = %v, %v", ok, err)
	}
	if err := LinkDir(target, link); err != nil {
		t.Fatal(err)
	}
	if ok, err := IsDirLink(link); err != nil || !ok {
		t.Fatalf("linked dir IsDirLink = %v, %v", ok, err)
	}
	checkContents(t, filepath.Join(link, "nested", "data.txt"), "cached-payload")
	if err := UnlinkDir(link); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(link); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("link still exists after UnlinkDir: %v", err)
	}
	if ok, err := IsDirLink(link); err != nil || ok {
		t.Fatalf("unlinked IsDirLink = %v, %v", ok, err)
	}
	// Target directory and its contents must remain intact after UnlinkDir.
	checkContents(t, marker, "cached-payload")
	if err := UnlinkDir(link); err != nil {
		t.Fatalf("second UnlinkDir failed: %v", err)
	}
}

func checkDirLinkErrors(t *testing.T) {
	root := t.TempDir()
	realDir := filepath.Join(root, "real")
	if err := os.MkdirAll(realDir, 0755); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(realDir, "keep.txt")
	if err := os.WriteFile(keep, []byte("preserve"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := UnlinkDir(realDir); err == nil {
		t.Fatal("UnlinkDir accepted a real directory")
	}
	checkContents(t, keep, "preserve")
	if err := UnlinkDir(keep); err == nil {
		t.Fatal("UnlinkDir accepted a regular file")
	}
	checkContents(t, keep, "preserve")
	if err := LinkDir(keep, filepath.Join(root, "file-link")); err == nil {
		t.Fatal("LinkDir accepted a regular file target")
	}
	if err := LinkDir(filepath.Join(root, "absent"), filepath.Join(root, "absent-link")); err == nil {
		t.Fatal("LinkDir accepted a missing target")
	}
	// A dangling link whose target was removed must still be detected and unlinked.
	tempTarget := filepath.Join(root, "temp-target")
	if err := os.MkdirAll(tempTarget, 0755); err != nil {
		t.Fatal(err)
	}
	dangling := filepath.Join(root, "dangling")
	if err := LinkDir(tempTarget, dangling); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(tempTarget); err != nil {
		t.Fatal(err)
	}
	if ok, err := IsDirLink(dangling); err != nil || !ok {
		t.Fatalf("dangling link IsDirLink = %v, %v", ok, err)
	}
	if err := UnlinkDir(dangling); err != nil {
		t.Fatalf("UnlinkDir dangling: %v", err)
	}
}
