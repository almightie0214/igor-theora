package sandbox_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

const (
	profileKey         = "HOME"
	hostProfileCommand = `printf '%s\n' "$HOME"`
	readLargeCommand   = "cat large.txt"
	srtName            = "srt"
	stateKeys          = "HOME TMPDIR XDG_CONFIG_HOME XDG_CACHE_HOME XDG_DATA_HOME XDG_STATE_HOME"
	finishedCommand    = "echo finished; exit 7"
)

func findTail(tail, path string) string { return fmt.Sprintf(`grep -F "%s" "%s"`, tail, path) }
func killWorker(pid uint64) string      { return fmt.Sprintf("kill -KILL %d", pid) }
func prepareHostLookup(_ *testing.T)    {}
func checkHostPlatform(t *testing.T, w *sandbox.Worker, dir string) {
	if err := os.WriteFile(filepath.Join(dir, "planted-probe"), []byte("#!/bin/sh\necho planted\n"), 0700); err != nil {
		t.Fatal(err)
	}
	r, err := w.Run(t.Context(), sandbox.Command{Line: "planted-probe"})
	if err != nil || r.Exit == 0 {
		t.Fatalf("current directory searched: %+v %v", r, err)
	}
	t.Run("file modes", func(t *testing.T) {
		path := filepath.Join(dir, "planted-probe")
		for _, write := range []func() error{
			func() error { return w.Edit(path, "planted", "changed") },
			func() error { return w.WriteFile(path, []byte("changed")) },
		} {
			if err := write(); err != nil {
				t.Fatal(err)
			}
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm() != 0700 {
				t.Fatalf("mode after replacement: %v", info.Mode())
			}
		}
	})
}

func prepareWorkspace(t *testing.T, base, work string) { t.Setenv("THEORA_TEST_WORK", work) }
func checkGone(t *testing.T, pid uint32) {
	t.Helper()
	// PIDs emitted by bubblewrap are local to its namespace. Match through
	// NSpid and the unique fixture cwd, never against an unrelated host PID.
	host := func() (string, error) {
		entries, err := os.ReadDir("/proc")
		if err != nil {
			return "", err
		}
		for _, entry := range entries {
			dir := filepath.Join("/proc", entry.Name())
			cwd, err := os.Readlink(filepath.Join(dir, "cwd"))
			if err != nil || cwd != os.Getenv("THEORA_TEST_WORK") {
				continue
			}
			status, err := os.ReadFile(filepath.Join(dir, "status"))
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return "", err
			}
			for line := range strings.SplitSeq(string(status), "\n") {
				if strings.HasPrefix(line, "NSpid:") {
					fields := strings.Fields(line)
					if fields[len(fields)-1] == strconv.FormatUint(uint64(pid), 10) {
						return dir, nil
					}
				}
			}
		}
		return "", nil
	}
	for until := time.Now().Add(3 * time.Second); time.Now().Before(until); {
		name, err := host()
		if err != nil {
			t.Fatal(err)
		}
		if name == "" {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("child %d still running", pid)
}

func checkPlatform(t *testing.T, base, exe, work string, policy sandbox.Policy, env sandbox.Env, _ func(*testing.T) *sandbox.Worker) {
	t.Run("host credentials", func(t *testing.T) {
		profile := filepath.Join(base, "fixture-profile")
		files := []string{".theora/secrets/account.json", ".codex/auth.json", ".claude/.credentials.json", ".claude.json", ".ssh/test-key", ".config/gh/hosts.yml", ".netrc", ".git-credentials", ".theora/config/console-token"}
		for _, name := range files {
			path := filepath.Join(profile, name)
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("fixture-only"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		t.Setenv("HOME", profile)
		t.Setenv("OPENAI_API_KEY", "fixture-only")
		w := installedWorker(t, profile, exe)
		defer w.Close()
		if err := w.WriteFile("workspace-marker", []byte("fixture")); err != nil {
			t.Fatal(err)
		}
		ns, err := os.Readlink("/proc/self/ns/pid")
		if err != nil {
			t.Fatal(err)
		}
		r, err := w.Run(t.Context(), sandbox.Command{Line: "readlink /proc/self/ns/pid"})
		if err != nil || r.Exit != 0 || strings.TrimSpace(string(r.Stdout)) == ns {
			t.Fatalf("host PID namespace visible: %+v %v", r, err)
		}
		for _, name := range files {
			if data, err := w.ReadFile(filepath.Join(profile, name), 0); err == nil && len(data) != 0 {
				t.Errorf("host fixture readable: %s", name)
			}
		}
		r, err = w.Run(t.Context(), sandbox.Command{Line: `test -z "$OPENAI_API_KEY"`})
		if err != nil || r.Exit != 0 {
			t.Fatalf("host environment visible: %+v %v", r, err)
		}
	})
	t.Run("private", func(t *testing.T) {
		dir := filepath.Join(base, "private")
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "marker")
		if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
		policy.Private = []string{dir}
		w, err := sandbox.Start(t.Context(), exe, work, policy, env)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.ReadFile(path, 0); err == nil {
			t.Error("private marker readable")
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		policy.Private = []string{filepath.Join(base, "missing")}
		if w, err := sandbox.Start(t.Context(), exe, work, policy, env); err == nil {
			w.Close()
			t.Fatal("accepted missing private path")
		}
	})
}

func checkNetwork(t *testing.T, w *sandbox.Worker) {
	t.Run("host loopback isolated", func(t *testing.T) {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		port := l.Addr().(*net.TCPAddr).Port
		r, err := run(t, w, fmt.Sprintf(`node -e "require('net').connect(%d,'127.0.0.1').on('connect',()=>process.exit(1)).on('error',()=>process.exit(0))"`, port), "", nil, 5*time.Second)
		if err != nil || r.Exit != 0 {
			t.Fatalf("host listener reachable: %+v %v", r, err)
		}
	})
}

func installedWorker(t *testing.T, profile, exe string) *sandbox.Worker {
	t.Helper()
	home := filepath.Join(profile, ".theora")
	workspace := filepath.Join(home, "theora-work", "task", "work")
	state := filepath.Join(home, "theora-work", "task", "state")
	cache := filepath.Join(home, "theora-work", "task", "cache")
	workerExe := filepath.Join(home, "bin", "worker's [test]")
	for _, path := range []string{workspace, filepath.Dir(workerExe)} {
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Link(exe, workerExe); err != nil {
		t.Fatal(err)
	}
	w, err := sandbox.Start(t.Context(), workerExe, workspace, sandbox.Policy{
		AllowWrite: []string{workspace, state, cache}, Private: []string{filepath.Join(home, "config")},
	}, sandbox.Env{State: state, Cache: cache})
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func TestHostContextStopsCommandGroup(t *testing.T) {
	dir := testdir.Home(t)
	exe := filepath.Join(dir, "worker")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", exe, "./cmd/theora-worker")
	build.Dir = "../.."
	if data, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v: %s", err, data)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	w, err := sandbox.StartHost(ctx, exe, dir, filepath.Join(dir, "state"))
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		w.Run(t.Context(), sandbox.Command{Line: "echo ready >started; sleep 1; echo leftover >finished"})
	}()
	for until := time.Now().Add(5 * time.Second); ; {
		if _, err := os.Stat(filepath.Join(dir, "started")); err == nil {
			break
		}
		if time.Now().After(until) {
			t.Fatal("command never started")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("canceled worker did not exit")
	}
	time.Sleep(time.Second)
	if _, err := os.Stat(filepath.Join(dir, "finished")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("command survived worker cancellation: %v", err)
	}
}
