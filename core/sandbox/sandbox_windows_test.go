package sandbox_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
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
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(repo, ".theora", "srt-test")
	work := filepath.Join(base, "work")
	denied := filepath.Join(base, "denied")
	for _, dir := range []string{work, denied, filepath.Join(work, "nested")} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("TEMP", base)
	t.Setenv("TMP", base)
	exe := filepath.Join(base, "worker "+rand.Text()+".exe")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", exe, "./cmd/theora-worker")
	build.Dir = repo
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build worker: %v: %s", err, output)
	}
	t.Cleanup(func() { os.Remove(exe) })
	secret := filepath.Join(denied, "sentinel")
	if err := os.WriteFile(secret, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	policy := sandbox.Policy{AllowWrite: []string{work}, DenyRead: []string{denied}, AllowedDomains: []string{"registry.npmjs.org"}}
	start := func(t *testing.T) *sandbox.Worker {
		t.Helper()
		w, err := sandbox.Start(t.Context(), exe, work, policy)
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
	})
	t.Run("readable-secret", func(t *testing.T) {
		profile := filepath.Join(base, "fixture-home")
		path := filepath.Join(profile, ".ssh")
		if err := os.MkdirAll(path, 0755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("USERPROFILE", profile)
		w, err := sandbox.Start(t.Context(), exe, work, policy)
		if w != nil {
			w.Close()
		}
		if err == nil || !strings.Contains(err.Error(), path) {
			t.Fatalf("expected refusal naming %s, got %v", path, err)
		}
		t.Log(err)
	})
	t.Run("worker-death", func(t *testing.T) {
		w := start(t)
		defer w.Close()
		kill := fmt.Sprintf(`powershell -NoProfile -Command "Stop-Process -Name '%s' -Force"`, strings.TrimSuffix(filepath.Base(exe), ".exe"))
		if r, err := w.Run(kill, "", nil, 5*time.Second); err == nil {
			t.Fatalf("worker survived: exit %d, %s%s", r.ExitCode, r.Stdout, r.Stderr)
		}
		for range 2 {
			done := make(chan error, 1)
			go func() { _, err := w.ReadFile("edit"); done <- err }()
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
		r, err := w.Run(`node -e "console.log(process.env.SRT_TEST_VALUE,process.cwd());console.error('err');process.exitCode=7"`, dir, map[string]string{"SRT_TEST_VALUE": "two words"}, time.Second*5)
		if err != nil || r.ExitCode != 7 || !strings.EqualFold(strings.TrimSpace(string(r.Stdout)), "two words "+dir) || strings.TrimSpace(string(r.Stderr)) != "err" {
			t.Fatalf("code=%d stdout=%q stderr=%q err=%v", r.ExitCode, r.Stdout, r.Stderr, err)
		}
	})
	t.Run("bounded shell output", func(t *testing.T) {
		const limit = 8 << 10
		r, err := w.Run(`node -e "const w=require('fs').writeSync; const b=Buffer.alloc(65536,120); for(const fd of [1,2]){w(fd,'head'+fd); for(let i=0;i<512;i++) w(fd,b); w(fd,'tail'+fd)} process.exitCode=37"`, "", nil, 0)
		if err != nil || r.ExitCode != 37 {
			t.Fatalf("exit %d: %v", r.ExitCode, err)
		}
		for i, out := range [][]byte{r.Stdout, r.Stderr} {
			fd := i + 1
			if len(out) > limit || !bytes.Contains(out, []byte("truncated")) ||
				!bytes.HasPrefix(out, []byte(fmt.Sprintf("head%d", fd))) || !bytes.HasSuffix(out, []byte(fmt.Sprintf("tail%d", fd))) {
				t.Fatalf("stream %d: unexpected excerpt (%d bytes)", fd, len(out))
			}
		}
		r, err = w.Run(`node -e "process.stdout.write('x'.repeat(8192));process.stderr.write('y'.repeat(8193))"`, "", nil, 0)
		if err != nil || r.ExitCode != 0 || !bytes.Equal(r.Stdout, bytes.Repeat([]byte("x"), limit)) ||
			len(r.Stderr) > limit || !bytes.Contains(r.Stderr, []byte("truncated")) {
			t.Fatalf("at limit: exit %d, stdout %d bytes, stderr %d bytes, err %v", r.ExitCode, len(r.Stdout), len(r.Stderr), err)
		}
	})
	t.Run("timeout", func(t *testing.T) {
		name := "late-" + rand.Text()
		script := fmt.Sprintf("console.log('started');setTimeout(()=>require('fs').writeFileSync('%s','late'),1400)", name)
		r, err := w.Run(`node -e "`+script+`"`, "", nil, time.Second)
		if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(string(r.Stdout), "started") {
			t.Fatalf("timeout: %q, %v", r.Stdout, err)
		}
		r, err = w.Run("echo alive", "", nil, time.Second)
		if err != nil || r.ExitCode != 0 || strings.TrimSpace(string(r.Stdout)) != "alive" {
			t.Fatalf("after timeout: %+v %v", r, err)
		}
		time.Sleep(time.Second)
		if _, err := os.Stat(filepath.Join(work, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("descendant marker: %v", err)
		}
	})
	t.Run("network", func(t *testing.T) {
		for _, domain := range []string{"registry.npmjs.org", "example.com"} {
			cmd := fmt.Sprintf(`node -e "fetch('https://%s').then(r=>{console.log(r.status);process.exitCode=r.ok?0:1}).catch(e=>{console.log(e.message,e.cause?.code);process.exitCode=1})"`, domain)
			r, err := w.Run(cmd, "", nil, 20*time.Second)
			t.Logf("%s: exit %d, %s %s", domain, r.ExitCode, r.Stdout, r.Stderr)
			if err != nil || (r.ExitCode == 0) != (domain == "registry.npmjs.org") {
				t.Fatalf("%s: %v, exit %d", domain, err, r.ExitCode)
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
			r, err := w.Run("exit 0", "", nil, time.Second*3)
			if err != nil || r.ExitCode != 0 {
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
	if got, err := w.ReadFile("data"); err != nil || !bytes.Equal(got, data) {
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
	if _, err := w.ReadFile(secret); err == nil {
		t.Fatal("read under denyRead succeeded")
	} else {
		t.Logf("denyRead: %s", err)
	}
}

func checkBuild(t *testing.T, w *sandbox.Worker, repo, base, work string) {
	t.Helper()
	// Populate outside srt, then give the worker read-only access
	// to modules and a writable compilation cache.
	modules := filepath.Join(base, "modules")
	download := exec.CommandContext(t.Context(), "go", "mod", "download")
	download.Dir = repo
	download.Env = append(os.Environ(), "GOMODCACHE="+modules)
	if output, err := download.CombinedOutput(); err != nil {
		t.Fatalf("prefetch modules: %v: %s", err, output)
	}
	cache, err := os.MkdirTemp(work, "build-cache-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(cache); err != nil {
			t.Error(err)
		}
	})
	env := map[string]string{"GOMODCACHE": modules, "GOCACHE": cache, "GOPROXY": "off", "GOTELEMETRY": "off", "GOTMPDIR": work, "TEMP": work, "TMP": work}
	now := time.Now()
	r, err := w.Run("go build ./...", repo, env, 4*time.Minute)
	t.Logf("go build ./...: exit %d in %s, %s%s", r.ExitCode, time.Since(now), r.Stdout, r.Stderr)
	if err != nil || r.ExitCode != 0 {
		t.Fatalf("build: %v, exit %d", err, r.ExitCode)
	}
}
