package fileio

import (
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
