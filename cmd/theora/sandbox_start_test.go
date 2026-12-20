package main_test

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Run serially in this binary on Windows to keep permission cleanup within the 1.5 s stall limit.
func TestSRTCancelSandboxStartup(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Parallel()
	}
	for _, action := range []string{"switch", "stall"} {
		t.Run(action, func(t *testing.T) {
			if runtime.GOOS != "windows" {
				t.Parallel()
			}
			testdir.SRT(t)
			env, connect := blockStartup(t)
			home, profile := configuredHome(t)
			provider := make(chatProvider)
			api := startConsole(t, home, profile, testdir.ModelServer(t, provider.chatServe), env)
			c := &sandboxChat{testConsole: api, home: home, profile: profile, repo: projectRepo(t), mode: "auto", eventsCh: api.events(t.Context(), ""), provider: provider}
			// The session, not the already running console, reads this limit.
			testdir.WriteJSON(t, filepath.Join(home, "config", "theora.json"), map[string]any{
				"roles": allRoles(modelTarget("openai", "chat")), "no_progress_minutes": 0.025,
			})
			c.sandboxOpen()
			c.sandboxSend(action, testdir.CallReply("shell", "command", "echo interrupted"))
			writer := startupWriter(t, connect, c.eventsCh)
			defer writer.Close()
			if action == "switch" {
				c.call("PUT", c.path+"/mode", map[string]string{"mode": "full"}, 200)
			} else {
				// Keep transferring bytes for longer than the configured 1.5 s.
				until := time.Now().Add(2300 * time.Millisecond)
				for time.Now().Before(until) {
					if _, err := writer.WriteString(" "); err != nil {
						t.Fatalf("stopped while progressing: %v", err)
					}
					time.Sleep(100 * time.Millisecond)
				}
			}
			got := c.sandboxResult(action)
			if !strings.Contains(got, "error:") {
				t.Fatal(got)
			}
			for _, it := range c.view(c.path).Items {
				if it.Kind == "notice" {
					t.Log(it.Text)
				}
			}
			waitBoxes(t, home, profile, 0)
			checkStartupNotice(t, c, action, got)
		})
	}
}

func checkStartupNotice(t *testing.T, c *sandboxChat, action, got string) {
	t.Helper()
	var notice string
	for _, it := range c.view(c.path).Items {
		if it.Kind == "notice" && strings.Contains(it.Text, "샌드박스를 띄우지 못함") {
			notice = it.Text
		}
	}
	if action == "switch" && notice != "" {
		t.Fatal(notice)
	}
	if action == "stall" {
		// The launcher uses the registered project path, folded on Windows.
		want := "theora-srt · 작업 폴더 " + fileio.NormalizedPath(c.repo) + " · 상태 "
		if !strings.Contains(notice, want) || !strings.Contains(notice, "1.5s 동안 출력·입출력 진전 없음") {
			t.Fatalf("expected stall for %q after input stopped, notice %q, result %s", want, notice, got)
		}
	}
}

func startupWriter(t *testing.T, connect func() (*os.File, error), events consoleEvents) *os.File {
	t.Helper()
	type connection struct {
		writer *os.File
		err    error
	}
	connected := make(chan connection, 1)
	go func() { file, err := connect(); connected <- connection{file, err} }()
	pipe := receive(t, connected, events, "launcher opening startup pipe")
	if pipe.err != nil {
		t.Fatal(pipe.err)
	}
	writer := pipe.writer

	return writer
}

// Run serially in this binary on Windows to keep permission cleanup within the 1.5 s stall limit.
func TestSRTTaskStartupStall(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Parallel()
	}
	testdir.SRT(t)
	j := consoleNewJob(t)
	env, connect := blockStartup(t)
	testdir.WriteJSON(t, filepath.Join(j.home, "config", "theora.json"), map[string]any{
		"roles": allRoles(modelTarget("openai", "chat")), "no_progress_minutes": 0.025,
	})
	model := testdir.ModelServer(t, j.answer())
	cmd := childCLI(t, j.home, j.profile, model, "run", j.id)
	cmd.Env = append(cmd.Env, env)
	result := make(chan string, 1)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	activity, waitTree := trackRun(t, cmd.Process)
	go func() { _ = cmd.Wait(); result <- out.String() }()
	writer := startupWriter(t, connect, consoleEvents{activity: activity})
	defer writer.Close()
	got := receive(t, result, consoleEvents{activity: activity}, "stalled Task launcher")
	waitTree()
	if !strings.Contains(got, "진전 없음") || !strings.Contains(got, "theora-srt") || !strings.Contains(got, "1.5s") {
		t.Fatalf("Task did not report its configured stall limit: %s", got)
	}
}
