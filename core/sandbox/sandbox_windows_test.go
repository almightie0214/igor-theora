package sandbox_test

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func checkHostPlatform(t *testing.T, w *sandbox.Worker, dir string) {
	t.Helper()
	// A program written into the project must not shadow a PATH command.
	if err := os.WriteFile(filepath.Join(dir, "planted-probe.bat"), []byte("@echo planted"), 0600); err != nil {
		t.Fatal(err)
	}
	planted, err := w.Run(t.Context(), sandbox.Command{Line: "planted-probe"})
	if err != nil || strings.Contains(string(planted.Stdout), "planted") {
		t.Fatalf("current directory searched: %q %v", planted.Stdout, err)
	}
}

func checkForgetUnder(t *testing.T, exe, work string, env sandbox.Env) {
	t.Helper()
	parent := filepath.Dir(work)
	env.Cache = parent + "-other"
	if err := os.Mkdir(env.Cache, 0700); err != nil {
		t.Fatal(err)
	}
	w, err := sandbox.Start(t.Context(), exe, work, sandbox.Policy{AllowWrite: []string{work, env.State, env.Cache}}, env)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{work, env.State, env.Cache} {
		if got := testdir.KeptRoots(t, path); !slices.ContainsFunc(got, func(root string) bool { return strings.EqualFold(root, path) }) {
			t.Fatalf("expected kept root %s, got %v", path, got)
		}
	}
	if err := sandbox.ForgetUnder(t.Context(), filepath.ToSlash(strings.ToUpper(parent)), env.State); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{parent, env.State} {
		if got := testdir.KeptRoots(t, path); len(got) != 0 {
			t.Errorf("remaining kept roots: %v", got)
		}
	}
	if got := testdir.KeptRoots(t, env.Cache); !slices.ContainsFunc(got, func(root string) bool { return strings.EqualFold(root, env.Cache) }) {
		t.Errorf("sibling kept root %s: %v", env.Cache, got)
	}
}

// checkLoopback needs srt-win installed with --allow-loopback.
func checkLoopback(t *testing.T, w *sandbox.Worker) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		if c, err := l.Accept(); err == nil {
			c.Write([]byte("ok"))
			c.Close()
		}
	}()
	port := l.Addr().(*net.TCPAddr).Port
	cmd := fmt.Sprintf(`node -e "require('net').connect(%d,'127.0.0.1').on('data',d=>process.stdout.write(d)).on('error',e=>{console.log(e.code);process.exitCode=1})"`, port)
	r, err := run(t, w, cmd, "", nil, 20*time.Second)
	if err != nil || r.Exit != 0 || string(r.Stdout) != "ok" {
		t.Fatalf("loopback: %v, exit %d, %s %s", err, r.Exit, r.Stdout, r.Stderr)
	}
}

func checkPrivatePaths(t *testing.T, base, exe, work string, policy sandbox.Policy, env sandbox.Env) {
	t.Helper()
	for _, name := range []string{"config", "data", "projects", "missing"} {
		path := filepath.Join(base, name)
		if name != "missing" {
			if err := os.Mkdir(path, 0700); err != nil {
				t.Fatal(err)
			}
		}
		p := policy
		p.Private = []string{path}
		w, err := sandbox.Start(t.Context(), exe, work, p, env)
		if w != nil {
			w.Close()
			t.Fatal("worker accepted", path)
		}
		if err == nil || !strings.Contains(err.Error(), path) {
			t.Fatal(path, err)
		}
	}
}

// srt's proxy needs two ports in the range srt-win permits; another program holds the rest.
func checkProxyPortsTaken(t *testing.T, start func(*testing.T) *sandbox.Worker, startAgain func() (*sandbox.Worker, error)) {
	var held []net.Listener
	defer func() {
		for _, l := range held {
			l.Close()
		}
	}()
	for port := 60080; port <= 60089; port++ {
		if l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port)); err == nil {
			held = append(held, l)
		}
	}
	if len(held) < 2 {
		t.Fatalf("only %d proxy ports free", len(held))
	}
	held[0].Close()
	held[1].Close()
	held = held[2:]
	first := start(t)
	second := make(chan error, 1)
	go func() {
		w, err := startAgain()
		if err == nil {
			err = w.Close()
		}
		second <- err
	}()
	time.Sleep(2 * time.Second) // let the second Start find every port taken
	select {
	case err := <-second:
		t.Fatalf("second worker did not wait for a proxy port: %v", err)
	default:
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-second; err != nil {
		t.Fatal(err)
	}
}

func checkNetwork(t *testing.T, w *sandbox.Worker) {
	t.Run("network-errors", func(t *testing.T) {
		for signal, hint := range map[string]string{"SEC_E_NO_CREDENTIALS": "Schannel", "connect ECONNREFUSED": "direct TCP"} {
			r, err := w.Run(t.Context(), sandbox.Command{Line: "echo " + signal + " 1>&2 & exit /b 1"})
			if err != nil || r.Exit != 1 || !strings.Contains(string(r.Stderr), signal) || !strings.Contains(string(r.Stderr), hint) {
				t.Fatalf("%s: %v %s", signal, err, r.Stderr)
			}
		}
	})
	t.Run("bounded network error", func(t *testing.T) {
		const signal = "SEC_E_NO_CREDENTIALS"
		r, err := run(t, w, `node -e "process.stderr.write('\u20ac'.repeat(3000)+'SEC_E_NO_CREDENTIALS');process.exitCode=1"`, "", nil, 0)
		if err != nil || r.Exit != 1 || !r.Truncated || !utf8.Valid(r.Stderr) || !bytes.Contains(r.Stderr, []byte("Schannel")) {
			t.Fatalf("network hint: exit %d, stderr %q, err %v", r.Exit, r.Stderr, err)
		}
		path := savedOutput(t, r.Stderr, 9000+len(signal))
		want := strings.Repeat("€", 3000) + signal
		if data, err := w.ReadFile(path, 0); err != nil || string(data) != want {
			t.Fatalf("raw network error: %d bytes, err %v", len(data), err)
		}
	})
	t.Run("network", func(t *testing.T) {
		for _, domain := range []string{"registry.npmjs.org"} {
			client := http.Client{Timeout: 10 * time.Second}
			resp, err := client.Get("https://" + domain + "/")
			if err != nil {
				t.Skipf("host HTTPS unavailable: %v", err)
			}
			resp.Body.Close()
			cmd := fmt.Sprintf(`node -e "fetch('https://%s').then(r=>{console.log(r.status);process.exitCode=r.ok?0:1}).catch(e=>{console.log(e.message,e.cause?.code);process.exitCode=1})"`, domain)
			r, err := run(t, w, cmd, "", nil, 20*time.Second)
			if err != nil || r.Exit != 0 || strings.TrimSpace(string(r.Stdout)) != "200" {
				t.Fatalf("%s: %v, exit %d", domain, err, r.Exit)
			}
		}
	})
	t.Run("loopback", func(t *testing.T) { checkLoopback(t, w) })
}

func prepareHostLookup(t *testing.T) {
	// The harness may inherit the setting; the worker must not depend on it.
	t.Setenv("NoDefaultCurrentDirectoryInExePath", "")
	os.Unsetenv("NoDefaultCurrentDirectoryInExePath")
}

func checkPlatform(t *testing.T, base, exe, work string, policy sandbox.Policy, env sandbox.Env, start func(*testing.T) *sandbox.Worker) {
	t.Run("forget under", func(t *testing.T) { checkForgetUnder(t, exe, work, env) })
	t.Run("proxy ports taken", func(t *testing.T) {
		checkProxyPortsTaken(t, start, func() (*sandbox.Worker, error) { return sandbox.Start(t.Context(), exe, work, policy, env) })
	})
	t.Run("readable-secret", func(t *testing.T) {
		profile := filepath.Join(base, "fixture-home")
		path := filepath.Join(profile, ".ssh")
		if err := os.MkdirAll(path, 0755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("USERPROFILE", profile)
		w, err := sandbox.Start(t.Context(), exe, work, policy, env)
		if w != nil {
			w.Close()
		}
		if err == nil || !strings.Contains(err.Error(), path) {
			t.Fatalf("expected refusal naming %s, got %v", path, err)
		}
	})
	t.Run("private", func(t *testing.T) {
		checkPrivatePaths(t, base, exe, work, policy, env)
	})
}

func cleanupGrants(t *testing.T, base string) {
	if err := sandbox.ForgetUnder(context.Background(), base); err != nil {
		t.Error(err)
	}
}

func prepareWorkspace(t *testing.T, base, work string) {
	t.Cleanup(func() { cleanupGrants(t, base) })
	// The production workspace parent permits stat but not enumeration.
	if out, err := exec.Command("icacls", filepath.Dir(work), "/deny", `srt-sandbox:(RD)`).CombinedOutput(); err != nil {
		t.Fatalf("workspace ACL: %v: %s", err, out)
	}
}

const (
	hostProfileCommand = "echo %USERPROFILE%"
	profileKey         = "USERPROFILE"
	readLargeCommand   = "type large.txt"
	srtName            = "srt.cmd"
)

func killWorker(pid uint64) string {
	return fmt.Sprintf(`powershell -NoProfile -Command "Stop-Process -Id %d -Force"`, pid)
}

func findTail(tail, path string) string { return fmt.Sprintf(`findstr /c:%s "%s"`, tail, path) }
