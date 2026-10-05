package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
)

func gitTest(t *testing.T, dir string, args ...string) {
	argv := append([]string{"-C", dir, "-c", "core.hooksPath=" + filepath.Join(dir, ".theora", "empty-hooks"), "-c", "commit.gpgsign=false"}, args...)
	cmd := exec.Command("git", argv...)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %q: %v %s", args, err, output)
	}
}

func gitProject(t *testing.T) string {
	dir := t.TempDir()
	gitTest(t, dir, "init", "-b", "main")
	gitTest(t, dir, "-c", "user.name=Test", "-c", "user.email=test@local", "commit", "--allow-empty", "-m", "initial")
	code, _, stderr := invoke(t, dir, "init")
	if code != 0 {
		t.Fatalf("init: %d %s", code, stderr)
	}
	return dir
}

func TestRunRefusesSecondInstance(t *testing.T) {
	dir, _ := projectStore(t)
	path := filepath.Join(dir, ".theora", "data", "run.lock")
	first, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	// The test process itself is the live holder.
	live := strconv.Itoa(os.Getpid()) + "\n"
	if _, err := first.WriteString(live); err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	code, _, stderr := invoke(t, dir, "run")
	data, err := os.ReadFile(path)
	if code != 1 || !strings.Contains(stderr, "run lock") || err != nil || string(data) != live {
		t.Fatalf("second instance: %d %s lock=%q %v", code, stderr, data, err)
	}
	// An unreadable pid is refused rather than treated as stale.
	for _, content := range []string{"", "not-a-pid\n", "0\n"} {
		writeTestFile(t, path, content)
		code, _, stderr := invoke(t, dir, "run")
		data, err := os.ReadFile(path)
		if code != 1 || !strings.Contains(stderr, "run lock") || err != nil || string(data) != content {
			t.Fatalf("unreadable pid %q: %d %s lock=%q %v", content, code, stderr, data, err)
		}
	}
}

func TestRunReplacesStaleLock(t *testing.T) {
	dir := gitProject(t)
	// A finished child process supplies a pid that is known to be dead.
	child := exec.Command(os.Args[0], "-test.run=^$")
	if err := child.Run(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, ".theora", "data", "run.lock")
	writeTestFile(t, path, strconv.Itoa(child.Process.Pid)+"\n")
	code, _, stderr := invoke(t, dir, "run")
	if code != 1 || !strings.Contains(stderr, "theora login") || strings.Contains(stderr, "run lock") {
		t.Fatalf("stale lock not replaced: %d %s", code, stderr)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("run lock leaked: %v", err)
	}
}

func TestRunWithoutAuthExplainsLogin(t *testing.T) {
	dir := gitProject(t)
	code, _, stderr := invoke(t, dir, "run")
	if code != 1 || !strings.Contains(stderr, "theora login") {
		t.Fatalf("missing auth: %d %s", code, stderr)
	}
	var record map[string]any
	if err := json.Unmarshal([]byte(stderr), &record); err != nil || record["level"] != "ERROR" {
		t.Fatalf("stderr is not slog JSON: %s %v", stderr, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".theora", "data", "run.lock")); !os.IsNotExist(err) {
		t.Fatalf("run lock leaked: %v", err)
	}
}

func TestLoginRefusesWhenAlreadyLoggedIn(t *testing.T) {
	dir, _ := projectStore(t)
	path := filepath.Join(dir, ".theora", "config", "codex-auth.json")
	writeTestFile(t, path, "existing credentials")
	code, out, stderr := invoke(t, dir, "login")
	data, err := os.ReadFile(path)
	if code != 1 || out != "" || !strings.Contains(stderr, "logout first") || err != nil || string(data) != "existing credentials" {
		t.Fatalf("login overwrite: %d %s %q %v", code, stderr, data, err)
	}
}

func TestLogoutRemovesFile(t *testing.T) {
	dir, _ := projectStore(t)
	path := filepath.Join(dir, ".theora", "config", "codex-auth.json")
	writeTestFile(t, path, "existing credentials")
	code, _, stderr := invoke(t, dir, "logout")
	if code != 0 || stderr != "" {
		t.Fatalf("logout: %d %s", code, stderr)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("auth remains: %v", err)
	}
}

func TestRunCancellationReleasesLock(t *testing.T) {
	dir := gitProject(t)
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, ".theora", "config", "codex-auth.json"), `{"access_token":"test","refresh_token":"test","account_id":"test","expires_at":"2099-01-01T00:00:00Z"}`)
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	// With no goals, the real engine resets and waits without contacting a provider.
	err = runEngine(ctx, cfg, nil)
	if err == nil {
		t.Fatal("run did not report cancellation")
	}
	if _, err := os.Stat(filepath.Join(dir, ".theora", "data", "run.lock")); !os.IsNotExist(err) {
		t.Fatalf("run lock leaked: %v", err)
	}
}
