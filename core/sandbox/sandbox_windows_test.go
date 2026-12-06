package sandbox_test

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/sandbox"
)

func TestSRT(t *testing.T) {
	if _, err := exec.LookPath("srt.cmd"); err != nil {
		t.Skipf("Windows npm srt unavailable: %v", err)
	}
	repo, base, work, secret, exe, env, policy := srtFixture(t)
	start := func(t *testing.T) *sandbox.Worker {
		t.Helper()
		w, err := sandbox.Start(t.Context(), exe, work, policy, env)
		if err != nil {
			t.Fatal(err)
		}
		return w
	}

	t.Run("resident", func(t *testing.T) {
		began := time.Now()
		w := start(t)
		defer func() {
			if err := w.Close(); err != nil {
				t.Error(err)
			}
		}()
		t.Logf("srt + worker + secret probe: %s", time.Since(began))
		checkResident(t, w, repo, base, work, secret)
		checkCommands(t, w, work, env)
		t.Run("implement-background", func(t *testing.T) { checkBackgroundSession(t, w) })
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
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		checkGone(t, pid)
		checkGone(t, second)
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
		t.Log(err)
	})
	t.Run("private", func(t *testing.T) {
		checkPrivatePaths(t, base, exe, work, policy, env)
	})
	t.Run("worker-death", func(t *testing.T) {
		w := start(t)
		defer w.Close()
		kill := fmt.Sprintf(`powershell -NoProfile -Command "Stop-Process -Name '%s' -Force"`, strings.TrimSuffix(filepath.Base(exe), ".exe"))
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
				t.Log(err)
			case <-time.After(5 * time.Second):
				t.Fatal("dead worker did not return")
			}
		}
	})
}

func checkResident(t *testing.T, w *sandbox.Worker, repo, base, work, secret string) {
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
	t.Run("bounded shell output", func(t *testing.T) {
		const limit = 8 << 10
		r, err := run(t, w, `node -e "const w=require('fs').writeSync; const b=Buffer.alloc(65536,120); for(const fd of [1,2]){w(fd,'head'+fd); for(let i=0;i<512;i++) w(fd,b); w(fd,'tail'+fd)} process.exitCode=37"`, "", nil, 0)
		if err != nil || !r.Truncated || r.Exit != 37 {
			t.Fatalf("exit %d: %v", r.Exit, err)
		}
		for i, out := range [][]byte{r.Stdout, r.Stderr} {
			fd := i + 1
			if len(out) > limit || !bytes.Contains(out, []byte("truncated")) ||
				!bytes.HasPrefix(out, []byte(fmt.Sprintf("head%d", fd))) || !bytes.HasSuffix(out, []byte(fmt.Sprintf("tail%d", fd))) {
				t.Fatalf("stream %d: unexpected excerpt (%d bytes)", fd, len(out))
			}
		}
		r, err = run(t, w, `node -e "process.stdout.write('x'.repeat(8192));process.stderr.write('y'.repeat(8193))"`, "", nil, 0)
		if err != nil || r.Exit != 0 || !bytes.Equal(r.Stdout, bytes.Repeat([]byte("x"), limit)) ||
			len(r.Stderr) > limit || !bytes.Contains(r.Stderr, []byte("truncated")) {
			t.Fatalf("at limit: exit %d, stdout %d bytes, stderr %d bytes, err %v", r.Exit, len(r.Stdout), len(r.Stderr), err)
		}
	})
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
			t.Logf("%s: exit %d, %s %s", domain, r.Exit, r.Stdout, r.Stderr)
			if err != nil || r.Exit != 0 || strings.TrimSpace(string(r.Stdout)) != "200" {
				t.Fatalf("%s: %v, exit %d", domain, err, r.Exit)
			}
		}
	})
	t.Run("build", func(t *testing.T) {
		checkBuild(t, w, repo, base, work)
	})
	t.Run("overhead", func(t *testing.T) {
		now := time.Now()
		const calls = 20
		for range calls {
			r, err := run(t, w, "exit 0", "", nil, time.Second*3)
			if err != nil || r.Exit != 0 {
				t.Fatalf("noop: %+v %v", r, err)
			}
		}
		t.Logf("%d resident cmd /c exit 0: mean %s", calls, time.Since(now)/calls)
	})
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
	} else {
		t.Logf("outside write: %s", err)
	}
	if _, err := os.Stat(outside); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("outside file state: %v", err)
	}
	if _, err := w.ReadFile(secret, 0); err == nil {
		t.Fatal("read under denyRead succeeded")
	} else {
		t.Logf("denyRead: %s", err)
	}
}

func run(t *testing.T, w *sandbox.Worker, line, dir string, env map[string]string, timeout time.Duration) (sandbox.Result, error) {
	t.Helper()
	return w.Run(t.Context(), sandbox.Command{Line: line, Dir: dir, Env: env, Timeout: timeout})
}

func checkBuild(t *testing.T, w *sandbox.Worker, repo, base, work string) {
	t.Helper()
	src := filepath.Join(work, "source")
	for _, name := range []string{"core", "cmd", "internal"} {
		if err := os.CopyFS(filepath.Join(src, name), os.DirFS(filepath.Join(repo, name))); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"go.mod", "go.sum"} {
		data, err := os.ReadFile(filepath.Join(repo, name))
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(src, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	vendor := exec.CommandContext(t.Context(), "go", "mod", "vendor")
	vendor.Dir = src
	if out, err := vendor.CombinedOutput(); err != nil {
		t.Fatalf("vendor: %v: %s", err, out)
	}
	build := exec.CommandContext(t.Context(), "go", "build", "./...")
	build.Dir = src
	build.Env = append(os.Environ(), "GOCACHE="+filepath.Join(base, "host-build"), "GOTELEMETRY=off", "GOPROXY=off")
	now := time.Now()
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("host build: %v: %s", err, out)
	}
	outside := time.Since(now)
	now = time.Now()
	r, err := run(t, w, "go build ./...", src, map[string]string{"GOTELEMETRY": "off", "GOPROXY": "off"}, 4*time.Minute)
	t.Logf("go build ./... (cold Go caches, vendored source copy): host %s, sandbox %s", outside, time.Since(now))
	if err != nil || r.Exit != 0 {
		t.Fatalf("sandbox build: %v, %+v: %s", err, r, r.Stderr)
	}
}

func srtFixture(t *testing.T) (repo, base, work, secret, exe string, env sandbox.Env, policy sandbox.Policy) {
	t.Helper()
	var err error
	repo, err = filepath.Abs("../..")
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
		t.Log(err)
	}
}
