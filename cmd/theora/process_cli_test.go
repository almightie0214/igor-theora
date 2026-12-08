package main_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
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

func processAddTask(t *testing.T, home, profile, repo string) string {
	t.Helper()
	spec, err := json.Marshal(map[string]any{"repo": repo, "base": "main", "outcome": "Publish the note", "criteria": []map[string]string{{"text": "The note is ready", "verify": "review"}}})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(testdir.New(t), "note.json")
	testdir.Write(t, path, string(spec))
	return addTaskCLI(t, home, profile, path)
}

// Behavior 91: status finds the installed home's Tasks from another directory and explains how to select a home outside an installation.
func TestProcessInstalledStatus(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	id := processAddTask(t, home, profile, chatRepo(t))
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
	if err := os.Link(cmd.Path, installed); err != nil {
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

// Behavior 92: starting a console prints a reachable address and a second start reports the existing address.
func TestProcessConsoleAddress(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	c := startConsole(t, home, profile, "")
	var health struct{ OK bool }
	c.get("/api/health", &health)
	if !health.OK {
		t.Fatal("console unavailable at the printed address")
	}
	child := childCLI(t, home, profile, "", "console", "--addr", "127.0.0.1:0")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	second := exec.CommandContext(ctx, child.Path, child.Args[1:]...)
	second.Env = child.Env
	out, err := second.CombinedOutput()
	if ctx.Err() != nil || !slices.Contains(strings.Fields(string(out)), c.base) {
		t.Fatalf("second console: %v: %s", err, out)
	}
}

// Behavior 93: the login link authenticates a client and the console rejects a change requested from another origin.
func TestProcessConsoleLogin(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	c := startConsole(t, home, profile, "")
	c.get("/api/tasks", new([]any))
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, c.base+"/api/conversations/mode", strings.NewReader(`{"mode":"auto"}`))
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
