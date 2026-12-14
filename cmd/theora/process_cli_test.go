package main_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behavior 90: asking for help shows the supported commands and their argument forms.
func TestProcessHelp(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	out, err := childCLI(t, home, profile, "", "-h").CombinedOutput()
	if err != nil {
		t.Fatalf("help: %v: %s", err, out)
	}
	for _, form := range []string{"console [--addr", "task add <file>", "run <task-id>", "status [task-id]", "tell <task-id>", "login <provider>", "logout <", "models [provider]"} {
		if !strings.Contains(string(out), form) {
			t.Errorf("missing %q in help: %s", form, out)
		}
	}
}

// Behavior 91: status finds the installed home's Tasks from another directory and explains how to select a home outside an installation.
func TestProcessInstalledStatus(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	id := registerTask(t, home, profile, projectRepo(t), "Publish the note", "The note is ready")
	cwd := testdir.New(t)
	cmd := childCLI(t, home, profile, "", "status")
	cmd.Dir = cwd
	cmd.Env = slices.DeleteFunc(cmd.Env, func(entry string) bool {
		key, _, _ := strings.Cut(entry, "=")
		return strings.EqualFold(key, "THEORA_HOME")
	})
	installed := filepath.Join(home, "bin", filepath.Base(cmd.Path))
	if err := os.Mkdir(filepath.Dir(installed), 0700); err != nil {
		t.Fatal(err)
	}
	testdir.CleanupBinary(t, installed)
	if err := copyExecutable(cmd.Path, installed); err != nil {
		t.Fatal(err)
	}
	status := exec.CommandContext(t.Context(), installed, "status")
	status.Dir, status.Env = cwd, cmd.Env
	out, err := status.CombinedOutput()
	if err != nil || !slices.Contains(strings.Fields(string(out)), id) {
		t.Fatalf("installed status: %v: %s", err, out)
	}
	out, err = cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "THEORA_HOME") {
		t.Fatalf("status outside installation: %v: %s", err, out)
	}
}

// Behavior H1: status and the console's initial account read locate the malformed settings.
func TestProcessBrokenSettings(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	path := filepath.Join(home, "config", "theora.json")
	testdir.Write(t, path, "{\n  !\n}")
	want := path + ":2:3:"
	out, err := childCLI(t, home, profile, "", "status").CombinedOutput()
	if err == nil || !strings.Contains(string(out), want) {
		t.Errorf("status: %s (%v)", out, err)
	}
	c := startConsole(t, home, profile, "")
	var health struct {
		Error string `json:"cleanup_error"`
	}
	c.waitCleanup()
	c.get("/api/health", &health)
	if !strings.Contains(health.Error, want) {
		t.Fatalf("startup cleanup: %q", health.Error)
	}
	var result struct{ Error string }
	if err := json.Unmarshal(c.call("GET", "/api/accounts", nil, 500), &result); err != nil || !strings.Contains(result.Error, want) {
		t.Fatalf("console: %q (%v)", result.Error, err)
	}
}

// Behavior 92: starting a console prints a reachable address and a second start reports the existing address.
func TestProcessConsoleAddress(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	c := startConsole(t, home, profile, "")
	c.waitCleanup()
	var health struct {
		OK      bool
		Warning string `json:"cleanup_warning"`
	}
	c.get("/api/health", &health)
	if !health.OK {
		t.Fatal("console unavailable at the printed address")
	}
	if runtime.GOOS == "windows" && !strings.Contains(health.Warning, "작업 개체 전체") {
		t.Fatalf("missing breakaway warning: %+v", health)
	}
	if c.guard == nil {
		t.Fatal("no cleanup process")
	}
	events := c.events(t.Context(), "")
	if err := c.guard.Kill(); err != nil {
		t.Fatal(err)
	}
	waitConsole(t, events, "lost watcher", func() bool {
		c.get("/api/health", &health)
		return health.OK && strings.Contains(health.Warning, "정리 프로세스 사용 불가")
	})
	child := childCLI(t, home, profile, "", "console", "--addr", "127.0.0.1:0")
	activity := make(testdir.OutputActivity, 1)
	ctx, cancel := testdir.IdleContext(t.Context(), activity, 10*time.Second)
	defer cancel()
	second := exec.CommandContext(ctx, child.Path, child.Args[1:]...)
	second.Env, second.SysProcAttr = child.Env, child.SysProcAttr
	var out bytes.Buffer
	output := io.MultiWriter(&out, activity)
	second.Stdout, second.Stderr = output, output
	err := second.Run()
	if ctx.Err() != nil || !slices.Contains(strings.Fields(out.String()), c.base) {
		t.Fatalf("second console: %v (%v): %s", err, context.Cause(ctx), &out)
	}
}

// Behavior 93: the login link authenticates a client and the console rejects a change requested from another origin.
// No console page lets a frame load a URL, so a drawing (a srcdoc frame) cannot move itself to another site.
func TestProcessConsoleLogin(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	c := startConsole(t, home, profile, "")
	c.get("/api/tasks", new([]any))
	// The page body comes from the web build, which a Go build does not produce, so a signed-in
	// page is checked only for getting past the login; the frame policy is set either way.
	for _, page := range []struct {
		client   *http.Client
		path     string
		signedIn bool
	}{{c.client, "/", true}, {c.client, "/c/spring/panel/canvas", true}, {http.DefaultClient, "/", false}} {
		resp, err := page.client.Get(c.base + page.path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if (resp.StatusCode == http.StatusUnauthorized) == page.signedIn || resp.Header.Get("Content-Security-Policy") != "frame-src 'none'" {
			t.Errorf("%s: %s, Content-Security-Policy %q", page.path, resp.Status, resp.Header.Get("Content-Security-Policy"))
		}
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, c.base+"/api/conversations", strings.NewReader(`{"mode":"auto"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", "https://other.example")
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("cross-origin change: %s", resp.Status)
	}
}
