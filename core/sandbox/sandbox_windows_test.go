package sandbox_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestStartHost(t *testing.T) {
	dir := testdir.Home(t)
	state := filepath.Join(dir, "state")
	exe := filepath.Join(dir, "worker space.exe")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", exe, "./cmd/theora-worker")
	build.Dir = "../.."
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build worker: %v: %s", err, out)
	}
	data := strings.Repeat("abcdef", 2000)
	if err := os.WriteFile(filepath.Join(dir, "large.txt"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	// The harness may inherit the setting; the worker must not depend on it.
	t.Setenv("NoDefaultCurrentDirectoryInExePath", "")
	os.Unsetenv("NoDefaultCurrentDirectoryInExePath")
	w, err := sandbox.StartHost(t.Context(), exe, dir, state)
	if err != nil {
		t.Fatal(err)
	}
	profile, err := w.Run(t.Context(), sandbox.Command{Line: "echo %USERPROFILE%"})
	if err != nil || profile.Exit != 0 || strings.TrimSpace(string(profile.Stdout)) != os.Getenv("USERPROFILE") {
		t.Fatalf("profile %q %v", profile.Stdout, err)
	}
	checkHostLookup(t, w, dir)
	r, err := w.Run(t.Context(), sandbox.Command{Line: "type large.txt"})
	if err != nil || !r.Truncated {
		t.Fatalf("run exit=%d truncated=%t: %v", r.Exit, r.Truncated, err)
	}
	path := savedOutput(t, r.Stdout, len(data))
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != data || filepath.Dir(path) != filepath.Join(state, "shell-output") {
		t.Fatalf("raw output %q: %v", path, err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
}

func checkHostLookup(t *testing.T, w *sandbox.Worker, dir string) {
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

func TestSRT(t *testing.T) {
	testdir.SRT(t)
	if _, err := exec.LookPath("srt.cmd"); err != nil {
		t.Skipf("Windows npm srt unavailable: %v", err)
	}
	base, work, secret, exe, env, policy := srtFixture(t)
	start := func(t *testing.T) *sandbox.Worker {
		t.Helper()
		w, err := sandbox.Start(t.Context(), exe, work, policy, env)
		if err != nil {
			t.Fatal(err)
		}
		return w
	}

	t.Run("forget under", func(t *testing.T) { checkForgetUnder(t, exe, work, env) })
	t.Run("overlapping grants", func(t *testing.T) { checkOverlappingGrants(t, exe, work, policy, env) })
	t.Run("resident", func(t *testing.T) {
		w := start(t)
		defer func() {
			if err := w.Close(); err != nil {
				t.Error(err)
			}
		}()
		checkResident(t, w, base, work, secret, env.State)
		checkCommands(t, w, work, env)
		t.Run("spawn", func(t *testing.T) { checkSpawn(t, w, false) })
	})
	t.Run("outside-state", func(t *testing.T) {
		for _, bad := range []sandbox.Env{{State: base, Cache: env.Cache}, {State: env.State, Cache: base}} {
			if w, err := sandbox.Start(t.Context(), exe, work, policy, bad); err == nil {
				w.Close()
				t.Fatal("accepted outside directory")
			}
		}
	})
	t.Run("close-background", func(t *testing.T) {
		w := start(t)
		defer w.Close()
		_, pid := backgroundPID(t, w)
		_, second := backgroundPID(t, w)
		checkSpawn(t, w, true)
		checkGone(t, pid)
		checkGone(t, second)
	})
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
	t.Run("worker-death", func(t *testing.T) {
		w := start(t)
		defer w.Close()
		pid := workerPID(t, w)
		kill := fmt.Sprintf(`powershell -NoProfile -Command "Stop-Process -Id %d -Force"`, pid)
		if r, err := run(t, w, kill, "", nil, 5*time.Second); err == nil {
			t.Fatalf("worker survived: exit %d, %s%s", r.Exit, r.Stdout, r.Stderr)
		}
		for range 2 {
			done := make(chan error, 1)
			go func() { _, err := w.ReadFile("edit", 0); done <- err }()
			select {
			case err := <-done:
				if err == nil {
					t.Fatal("dead worker returned success")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("dead worker did not return")
			}
		}
	})
}

func workerPID(t *testing.T, w *sandbox.Worker) uint64 {
	t.Helper()
	child, _, err := w.Spawn([]string{"node.exe", "-p", "process.ppid"}, nil, "parent.log", func(b []byte) { t.Errorf("worker PID probe: %s", b) })
	if err != nil {
		t.Fatal(err)
	}

	raw, err := io.ReadAll(child)
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Close(); err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 32)
	if err != nil || pid == 0 {
		t.Fatalf("worker PID %q: %v", raw, err)
	}
	return pid
}

func checkOverlappingGrants(t *testing.T, exe, work string, policy sandbox.Policy, env sandbox.Env) {
	t.Helper()
	for _, path := range []string{work, filepath.Join(work, "nested"), filepath.Dir(work)} {
		policy.ReadOnly = []string{path}
		w, err := sandbox.Start(t.Context(), exe, work, policy, env)
		if w != nil {
			w.Close()
		}
		if err == nil || !strings.Contains(err.Error(), "overlaps AllowWrite") {
			t.Fatalf("ReadOnly %s: %v", path, err)
		}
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

func checkResident(t *testing.T, w *sandbox.Worker, base, work, secret, state string) {
	t.Helper()
	t.Run("files", func(t *testing.T) {
		checkFiles(t, w, work, base, secret)
	})
	t.Run("shell", func(t *testing.T) {
		dir := filepath.Join(work, "nested")
		r, err := run(t, w, `node -e "console.log(process.env.SRT_TEST_VALUE,process.cwd());console.error('err');process.exitCode=7"`, dir, map[string]string{"SRT_TEST_VALUE": "two words"}, time.Second*5)
		if err != nil || r.Exit != 7 || !strings.EqualFold(strings.TrimSpace(string(r.Stdout)), "two words "+dir) || strings.TrimSpace(string(r.Stderr)) != "err" {
			t.Fatalf("code=%d stdout=%q stderr=%q err=%v", r.Exit, r.Stdout, r.Stderr, err)
		}
	})
	t.Run("output save failure", func(t *testing.T) {
		path := filepath.Join(state, "shell-output")
		if err := w.WriteFile(path, []byte("occupied")); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := os.Remove(path); err != nil {
				t.Error(err)
			}
		})
		r, err := run(t, w, `node -e "process.stdout.write('x'.repeat(100000)+'finished');process.exitCode=23"`, "", nil, 0)
		marker := regexp.MustCompile(`\n\[\.\.\. truncated: 100008 bytes; full output not saved: [^\r\n]+ \.\.\.\]\n`).Find(r.Stdout)
		if err != nil || r.Exit != 23 || !r.Truncated || len(r.Stdout) > 8192 || marker == nil || !bytes.HasSuffix(r.Stdout, []byte("finished")) {
			t.Fatalf("save failure: exit %d, stdout %q, err %v", r.Exit, r.Stdout, err)
		}
	})
	t.Run("bounded shell output", func(t *testing.T) {
		checkBoundedOutput(t, w, state)
	})
	t.Run("background output windows", func(t *testing.T) { checkOutputWindows(t, w, state) })
	t.Run("command output file", func(t *testing.T) { checkOutputFile(t, w, state) })
	t.Run("timeout", func(t *testing.T) {
		name := "late-" + rand.Text()
		script := fmt.Sprintf("console.log('started');setTimeout(()=>require('fs').writeFileSync('%s','late'),1400)", name)
		r, err := run(t, w, `node -e "`+script+`"`, "", nil, time.Second)
		if err != nil || r.Stopped != "timeout" || !strings.Contains(string(r.Stdout), "started") {
			t.Fatalf("timeout: %q, %v", r.Stdout, err)
		}
		r, err = run(t, w, "echo alive", "", nil, time.Second)
		if err != nil || r.Exit != 0 || strings.TrimSpace(string(r.Stdout)) != "alive" {
			t.Fatalf("after timeout: %+v %v", r, err)
		}
		time.Sleep(time.Second)
		if _, err := os.Stat(filepath.Join(work, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("descendant marker: %v", err)
		}
	})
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
	t.Run("build", func(t *testing.T) {
		checkBuild(t, w, work)
	})
}

var savedMarker = regexp.MustCompile(`\n\[\.\.\. truncated: (\d+) bytes; full output in ([^\r\n]+) \.\.\.\]\n`)

func savedOutput(t *testing.T, out []byte, size int) string {
	t.Helper()
	m := savedMarker.FindSubmatch(out)
	if len(out) > 8192 || m == nil || string(m[1]) != strconv.Itoa(size) || !filepath.IsAbs(string(m[2])) {
		t.Fatalf("expected marker for %d raw bytes, got %d bytes: %q", size, len(out), out)
	}
	return string(m[2])
}

func checkBoundedOutput(t *testing.T, w *sandbox.Worker, state string) {
	const size = 4 + 512*65536 + 5
	// Put the fd in the first payload byte. Short lines also let findstr select just the tail.
	cmd := `node -e "const w=require('fs').writeSync; const b=Buffer.from(('x'.repeat(1023)+'\n').repeat(64)); for(const fd of [1,2]){w(fd,'head');b[0]=48+fd;for(let i=0;i<512;i++) w(fd,b);w(fd,'tail'+fd)} process.exitCode=37"`
	r, err := run(t, w, cmd, "", nil, 0)
	if err != nil || !r.Truncated || r.Exit != 37 {
		t.Fatalf("exit %d: %v", r.Exit, err)
	}
	dir := filepath.Join(state, "shell-output")
	for i, out := range [][]byte{r.Stdout, r.Stderr} {
		fd := strconv.Itoa(i + 1)
		tail := "tail" + fd
		path := savedOutput(t, out, size)
		stream := []string{"stdout", "stderr"}[i]
		if filepath.Dir(path) != dir || !strings.HasSuffix(path, "-"+stream+"-1.log") ||
			!bytes.HasPrefix(out, []byte("head"+fd)) || !bytes.HasSuffix(out, []byte(tail)) {
			t.Fatalf("stream %s: unexpected excerpt or path %s", fd, path)
		}
		checkRawFile(t, w, path, fd)
	}
	checkOutputLimit(t, w)
}

func checkRawFile(t *testing.T, w *sandbox.Worker, path, fd string) {
	t.Helper()
	tail := "tail" + fd
	block := []byte(strings.Repeat(strings.Repeat("x", 1023)+"\n", 64))
	block[0] = fd[0]
	data, err := w.ReadFile(path, 0)
	if err != nil || len(data) != 4+512*len(block)+len(tail) || string(data[:4]) != "head" || !bytes.HasSuffix(data, []byte(tail)) {
		t.Fatalf("read %s: %d bytes, err %v", path, len(data), err)
	}
	for i := range 512 {
		start := 4 + i*len(block)
		if !bytes.Equal(data[start:start+len(block)], block) {
			t.Fatalf("block %d of %s differs", i, path)
		}
	}
	match, err := run(t, w, fmt.Sprintf(`findstr /c:%s "%s"`, tail, path), "", nil, 0)
	if err != nil || match.Exit != 0 || strings.TrimSpace(string(match.Stdout)) != tail {
		t.Fatalf("findstr %s: exit %d, err %v", path, match.Exit, err)
	}
}

func checkOutputLimit(t *testing.T, w *sandbox.Worker) {
	r, err := run(t, w, `node -e "process.stdout.write('x'.repeat(8192));process.stderr.write('y'.repeat(8193))"`, "", nil, 0)
	if err != nil || r.Exit != 0 || !r.Truncated || !bytes.Equal(r.Stdout, bytes.Repeat([]byte("x"), 8192)) {
		t.Fatalf("at limit: exit %d, stdout %d bytes, err %v", r.Exit, len(r.Stdout), err)
	}
	path := savedOutput(t, r.Stderr, 8193)
	if data, err := w.ReadFile(path, 0); err != nil || !bytes.Equal(data, bytes.Repeat([]byte("y"), 8193)) {
		t.Fatalf("stderr at limit: %d bytes, err %v", len(data), err)
	}
	if _, err := os.Stat(strings.TrimSuffix(path, "-stderr-1.log") + "-stdout-1.log"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stdout at limit: %v", err)
	}
}

func checkOutputWindows(t *testing.T, w *sandbox.Worker, state string) {
	const cmd = `node -e "const fs=require('fs');fs.writeSync(1,'a'.repeat(9000));const timer=setInterval(()=>{if(fs.existsSync('next-window')){clearInterval(timer);fs.writeSync(1,'b'.repeat(10000))}},20)"`
	id, err := w.Background(sandbox.Command{Line: cmd, Timeout: 20 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	for i, n := range []int{9000, 10000} {
		path := filepath.Join(state, "shell-output", fmt.Sprintf("%d-stdout-%d.log", id, i+1))
		waitForWindow(t, w, id, path, n, i == 1)
		r, done, err := w.Output(id)
		if err != nil || done != (i == 1) || !r.Truncated || savedOutput(t, r.Stdout, n) != path {
			t.Fatalf("window %d: done %t, err %v", i+1, done, err)
		}
		data, err := w.ReadFile(path, 0)
		if err != nil || !bytes.Equal(data, bytes.Repeat([]byte{byte('a' + i)}, n)) {
			t.Fatalf("window %d: %d bytes, err %v", i+1, len(data), err)
		}
		if i == 0 {
			if err := w.WriteFile("next-window", nil); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func waitForWindow(t *testing.T, w *sandbox.Worker, id uint64, path string, size int, final bool) {
	t.Helper()
	for until := time.Now().Add(10 * time.Second); time.Now().Before(until); {
		_, done, err := w.Status(id)
		if err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(path)
		if err == nil && info.Size() == int64(size) && done == final {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("timed out waiting for", path)
}

func checkOutputFile(t *testing.T, w *sandbox.Worker, state string) {
	dir := filepath.Join(state, "shell-output")
	logCount := func() int {
		entries, err := os.ReadDir(dir)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		return len(entries)
	}
	before := logCount()
	path := filepath.Join(state, "combined output.log")
	if err := w.WriteFile(path, nil); err != nil {
		t.Fatal(err)
	}
	r, err := w.Run(t.Context(), sandbox.Command{Line: `node -e "process.stdout.write('x'.repeat(9000));process.stderr.write('y'.repeat(10000))"`, OutputFile: path})
	if err != nil || r.Exit != 0 || !r.Truncated || logCount() != before {
		t.Fatalf("command output file: exit %d, err %v", r.Exit, err)
	}
	if savedOutput(t, r.Stdout, 9000) != path || savedOutput(t, r.Stderr, 10000) != path {
		t.Fatal("expected both markers to name", path)
	}
	data, err := w.ReadFile(path, 0)
	if err != nil || len(data) != 19000 || bytes.Count(data, []byte("x")) != 9000 || bytes.Count(data, []byte("y")) != 10000 {
		t.Fatalf("combined output: %d bytes, err %v", len(data), err)
	}
}

func checkFiles(t *testing.T, w *sandbox.Worker, work, base, secret string) {
	t.Helper()
	data := bytes.Repeat([]byte{0, 254, 10}, 100000)
	if err := w.WriteFile("data", data); err != nil {
		t.Fatal(err)
	}
	if got, err := w.ReadFile("data", 0); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("read %d bytes, want %d: %v", len(got), len(data), err)
	}
	if err := w.WriteFile("edit", []byte("hello aaa")); err != nil {
		t.Fatal(err)
	}
	for _, old := range []string{"", "absent", "a", "aa"} {
		if err := w.Edit("edit", old, "!"); err == nil {
			t.Fatalf("accepted ambiguous or missing %q", old)
		}
	}
	if err := w.Edit("edit", "hello", "안녕"); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(work, "edit")); err != nil || string(got) != "안녕 aaa" {
		t.Fatalf("edited file %q, %v", got, err)
	}
	outside := filepath.Join(base, "outside-"+rand.Text())
	if err := w.WriteFile(outside, []byte("unexpected")); err == nil {
		os.Remove(outside)
		t.Fatal("write outside allowWrite succeeded")
	}
	if _, err := os.Stat(outside); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("outside file state: %v", err)
	}
	if _, err := w.ReadFile(secret, 0); err == nil {
		t.Fatal("read under denyRead succeeded")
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

func run(t *testing.T, w *sandbox.Worker, line, dir string, env map[string]string, timeout time.Duration) (sandbox.Result, error) {
	t.Helper()
	return w.Run(t.Context(), sandbox.Command{Line: line, Dir: dir, Env: env, Timeout: timeout})
}

func checkBuild(t *testing.T, w *sandbox.Worker, work string) {
	t.Helper()
	for name, data := range map[string]string{"go.mod": "module example.test/probe\n\ngo 1.22\n", "main.go": "package main\nfunc main() {}\n"} {
		if err := w.WriteFile(name, []byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	r, err := run(t, w, "go build .", work, map[string]string{"GOTELEMETRY": "off", "GOPROXY": "off"}, time.Minute)
	if err != nil || r.Exit != 0 {
		t.Fatalf("sandbox build: %v, %+v", err, r)
	}
}

func srtFixture(t *testing.T) (base, work, secret, exe string, env sandbox.Env, policy sandbox.Policy) {
	t.Helper()
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Join(repo, ".theora"), 0700); err != nil {
		t.Fatal(err)
	}
	base, err = os.MkdirTemp(filepath.Join(repo, ".theora"), "srt-session-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(base); err != nil {
			t.Error(err)
		}
		if err := sandbox.ForgetUnder(context.Background(), base); err != nil {
			t.Error(err)
		}
	})
	work = filepath.Join(base, "theora-work", "work")
	denied := filepath.Join(base, "denied")
	for _, dir := range []string{work, denied, filepath.Join(work, "nested")} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	// The production workspace parent permits stat but not enumeration.
	if out, err := exec.Command("icacls", filepath.Dir(work), "/deny", `srt-sandbox:(RD)`).CombinedOutput(); err != nil {
		t.Fatalf("workspace ACL: %v: %s", err, out)
	}
	t.Setenv("USERPROFILE", filepath.Join(base, "profile"))
	t.Setenv("TEMP", base)
	t.Setenv("TMP", base)
	exe = filepath.Join(base, "worker "+rand.Text()+".exe")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", exe, "./cmd/theora-worker")
	build.Dir = repo
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build worker: %v: %s", err, output)
	}
	t.Cleanup(func() { os.Remove(exe) })
	secret = filepath.Join(denied, "sentinel")
	if err := os.WriteFile(secret, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	env = sandbox.Env{State: filepath.Join(base, "state"), Cache: filepath.Join(base, "cache")}
	policy = sandbox.Policy{AllowWrite: []string{work, env.State, env.Cache}, DenyRead: []string{denied}}
	for _, path := range []string{env.State, env.Cache} {
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	return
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
