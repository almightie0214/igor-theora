package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
)

func TestInPlaceBinary(t *testing.T) {
	testHome(t)
	t.Run("consecutive", inPlaceConsecutive)
	t.Run("quick-failure", inPlaceFailure)
	t.Run("startup-failure-under-installation-lock", inPlaceStartFailure)
	t.Run("no-candidate", inPlaceNoCandidate)
	t.Run("halt-restart", inPlaceHalt)
	t.Run("cleanup", inPlaceCleanup)
	t.Run("child-candidate-kept", inPlaceChildCandidate)
	t.Run("rename-error", inPlaceRenameError)
	t.Run("second-rename-error", inPlaceSecondRenameError)
}

func inPlaceConsecutive(t *testing.T) {
	testHome(t)
	ctx := contractContext(t)
	project := t.TempDir()
	opts := parentTestOptions(t, "theora.exe", io.Discard, io.Discard)
	heads := []string{strings.Repeat("0", 40), strings.Repeat("a", 40), strings.Repeat("b", 40)}
	calls := 0
	opts.launch = func(binary string, args []string, launch parentOptions, _ *childStderr) (int, error) {
		index := calls
		calls++
		if calls > 3 {
			t.Fatal("unbounded restart")
		}
		if binary != opts.binary {
			t.Fatal(binary)
		}
		a, err := parseArguments(args, project)
		if err != nil || a.binary != opts.binary {
			t.Fatal(a, err)
		}
		data, err := os.ReadFile(binary)
		state := savedParent(t, project)
		if err != nil || string(data) != heads[index] || state.Installed != heads[index] || state.Protocol != 3 {
			t.Fatal(string(data), state, err)
		}
		checkChildLaunchEnv(t, launch.childEnv, "")
		if index == 2 {
			if err := launch.steady(); err != nil {
				t.Fatal(err)
			}
			return 0, nil
		}
		writeTestFile(t, binary+".new", heads[index+1])
		return runChild(ctx, project, &engine.ErrRestartInto{})
	}
	code, err := superviseChildren(ctx, config.Default(project, ""), []string{"run", "--child"}, opts)
	if err != nil || code != 0 || calls != 3 {
		t.Fatal(code, err, calls)
	}
}

func inPlaceFailure(t *testing.T) {
	testHome(t)
	ctx := contractContext(t)
	project := t.TempDir()
	opts := parentTestOptions(t, "theora.exe", io.Discard, io.Discard)
	head := strings.Repeat("a", 40)
	calls := 0
	opts.launch = func(binary string, _ []string, launch parentOptions, _ *childStderr) (int, error) {
		calls++
		switch calls {
		case 1:
			writeTestFile(t, binary+".new", head)
			return runChild(ctx, project, &engine.ErrRestartInto{})
		case 2:
			old := binary + ".old-" + strings.Repeat("0", 12)
			if err := cleanBinary(binary, os.Remove); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(old); err != nil {
				t.Fatal("competing cleanup removed rollback image", err)
			}
			return 1, errors.New("startup failed")
		case 3:
			data, err := os.ReadFile(binary)
			state := savedParent(t, project)
			if err != nil || string(data) != strings.Repeat("0", 40) || state.Installed != string(data) || state.ReplaceFailed == nil || state.ReplaceFailed.Revision != head {
				t.Fatal(string(data), state, err)
			}
			checkChildLaunchEnv(t, launch.childEnv, head)
			return 0, nil
		default:
			t.Fatal("unbounded retry")
		}
		return 0, nil
	}
	code, err := superviseChildren(ctx, config.Default(project, ""), []string{"run", "--child"}, opts)
	if err != nil || code != 0 || calls != 3 {
		t.Fatal(code, err, calls)
	}
}

func inPlaceNoCandidate(t *testing.T) {
	testHome(t)
	ctx := contractContext(t)
	project := t.TempDir()
	opts := parentTestOptions(t, "theora.exe", io.Discard, io.Discard)
	writeTestFile(t, opts.binary+".build", "unfinished")
	calls := 0
	opts.launch = func(binary string, _ []string, _ parentOptions, _ *childStderr) (int, error) {
		calls++
		if binary != opts.binary || calls > 2 {
			t.Fatal(binary, calls)
		}
		if calls == 1 {
			return runChild(ctx, project, &engine.ErrRestartInto{})
		}
		return 0, nil
	}
	code, err := superviseChildren(ctx, config.Default(project, ""), []string{"run", "--child"}, opts)
	data, readErr := os.ReadFile(opts.binary + ".build")
	if code != 0 || err != nil || calls != 2 || readErr != nil || string(data) != "unfinished" {
		t.Fatal(code, err, calls, string(data), readErr)
	}
}

func inPlaceCleanup(t *testing.T) {
	testHome(t)
	binary := filepath.Join(t.TempDir(), "theora.exe")
	old := binary + ".old-" + strings.Repeat("a", 12)
	failed := binary + ".failed-" + strings.Repeat("b", 12)
	for _, path := range []string{binary, old, failed, binary + ".new", binary + ".build"} {
		writeTestFile(t, path, "image")
	}
	release, err := codex.LockFile(contractContext(t), binary+".lock")
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	if err := cleanBinary(binary, func(string) error { calls++; return nil }); err != nil || calls != 0 {
		t.Fatal(err, calls)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	if err := cleanBinary(binary, func(path string) error {
		calls++
		if path == old {
			return errors.New("image busy")
		}
		return os.Remove(path)
	}); err != nil || calls != 2 {
		t.Fatal(err, calls)
	}
	if _, err := os.Stat(old); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(failed); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if err := cleanBinary(binary, os.Remove); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	for _, path := range []string{binary, binary + ".new", binary + ".build"} {
		if _, err := os.Stat(path); err != nil {
			t.Fatal(path, err)
		}
	}
}

func inPlaceChildCandidate(t *testing.T) {
	testHome(t)
	for _, tc := range []struct {
		name     string
		halt     bool
		runErr   error
		wantCode int
	}{
		{"stop", false, context.Canceled, 0},
		{"halt", true, context.Canceled, 3},
		{"replace", false, &engine.ErrRestartInto{}, 3},
		{"failure", false, errors.New("child failed"), 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, _ := newHostFixture(t)
			binary := filepath.Join(t.TempDir(), "theora.exe")
			h.binary = binary
			writeTestFile(t, binary+".new", "last successful build")
			ctx, cancel := context.WithCancel(contractContext(t))
			cancel()
			h.signals = &childSignals{ctx: ctx, cancel: cancel, halted: tc.halt}
			code, err := runChild(ctx, t.TempDir(), h.shutdown(tc.runErr))
			if code != tc.wantCode || tc.wantCode == 1 && !errors.Is(err, tc.runErr) || tc.wantCode != 1 && err != nil {
				t.Fatal(code, err)
			}
			data, readErr := os.ReadFile(binary + ".new")
			if readErr != nil || string(data) != "last successful build" {
				t.Fatal(string(data), readErr)
			}
		})
	}
}

func inPlaceHalt(t *testing.T) {
	for _, candidate := range []bool{false, true} {
		name := "same-revision"
		if candidate {
			name = "candidate-revision"
		}
		t.Run(name, func(t *testing.T) {
			h, _ := newHostFixture(t)
			ctx := contractContext(t)
			project := t.TempDir()
			opts := parentTestOptions(t, "theora.exe", io.Discard, io.Discard)
			h.binary = opts.binary
			head := strings.Repeat("0", 40)
			if candidate {
				head = strings.Repeat("a", 40)
				writeTestFile(t, opts.binary+".new", head)
			}
			calls := 0
			opts.launch = func(binary string, _ []string, launch parentOptions, _ *childStderr) (int, error) {
				calls++
				if calls == 1 {
					haltCtx, cancel := context.WithCancel(ctx)
					h.signals = &childSignals{ctx: haltCtx, cancel: cancel, halted: true}
					return runChild(ctx, project, h.shutdown(context.Canceled))
				}
				if calls != 2 || binary != opts.binary {
					t.Fatal(binary, calls)
				}
				data, err := os.ReadFile(binary)
				state := savedParent(t, project)
				if err != nil || string(data) != head || state.Installed != head {
					t.Fatal(string(data), state, err)
				}
				if err := launch.steady(); err != nil {
					t.Fatal(err)
				}
				return 0, nil
			}
			if code, err := superviseChildren(ctx, config.Default(project, ""), []string{"run", "--child"}, opts); code != 0 || err != nil || calls != 2 {
				t.Fatal(code, err, calls)
			}
		})
	}
}

func inPlaceRenameError(t *testing.T) {
	testHome(t)
	opts := parentTestOptions(t, "theora.exe", io.Discard, io.Discard)
	head := strings.Repeat("a", 40)
	writeTestFile(t, opts.binary+".new", head)
	// A nonempty directory prevents the first rename on both supported platforms.
	writeTestFile(t, opts.binary+".old-"+strings.Repeat("0", 12)+"/occupied", "unrelated")
	r := parentReplacement{}
	if err := r.accept(contractContext(t), opts.binary, opts); err == nil {
		t.Fatal("rename succeeded")
	}
	data, err := os.ReadFile(opts.binary)
	if err != nil || string(data) != strings.Repeat("0", 40) {
		t.Fatal(string(data), err)
	}
	release, acquired, err := codex.TryLockFile(opts.binary + ".lock")
	if err != nil || !acquired {
		t.Fatal(acquired, err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
}

func inPlaceSecondRenameError(t *testing.T) {
	testHome(t)
	opts := parentTestOptions(t, "theora.exe", io.Discard, io.Discard)
	writeTestFile(t, opts.binary+".new", strings.Repeat("a", 40))
	read := opts.revision
	opts.revision = func(ctx context.Context, path string) (string, error) {
		head, err := read(ctx, path)
		if path == opts.binary {
			if err := os.Remove(opts.binary + ".new"); err != nil {
				t.Fatal(err)
			}
		}
		return head, err
	}
	r := parentReplacement{}
	if err := r.accept(contractContext(t), opts.binary, opts); err == nil {
		t.Fatal("missing candidate installed")
	}
	data, err := os.ReadFile(opts.binary)
	if err != nil || string(data) != strings.Repeat("0", 40) {
		t.Fatal(string(data), err)
	}
}
