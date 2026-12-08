package main_test

import (
	"bufio"
	"fmt"
	"net"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// The job announces its output, then holds a connection open for its lifetime.
func sandboxBackground(t *testing.T, question, tool string) (*sandboxChat, net.Conn) {
	t.Helper()
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := listener.Close(); err != nil {
			t.Error(err)
		}
	})
	const start = "Start the preview"
	command := "node preview.cjs"
	if runtime.GOOS == "linux" {
		// Let the worker reap the preview process directly when its job stops.
		command = "exec " + command
	}
	actions := map[string]func(codex.Request) codex.Item{
		start: sandboxCall("shell", "command", command, "background", true),
	}
	actions[question] = func(q codex.Request) codex.Item {
		for _, item := range slices.Backward(q.Items) {
			var id uint64
			if item.Kind == "function_call_output" {
				if _, err := fmt.Sscanf(item.Output, "id=%d", &id); err == nil {
					return testdir.Call(tool, "id", id)
				}
			}
		}
		return codex.Item{Kind: "message", Role: "assistant", Text: "Missing preview job ID"}
	}
	c := sandboxConsole(t, actions)
	port := listener.Addr().(*net.TCPAddr).Port
	testdir.Write(t, filepath.Join(c.repo, "preview.cjs"), fmt.Sprintf(`process.stdout.write("Preview ready\n", () => {
  const socket = require("node:net").connect(%d, "127.0.0.1", () => socket.write(process.pid + "\n"));
});`, port))
	c.sandboxOpen()
	c.sendMessage(c.path, start)
	c.sandboxAnswer(c.sandboxPending(), "allow_once")
	if got := c.sandboxReply(start); !strings.HasPrefix(got, "id=") {
		t.Fatalf("starting preview: %s", got)
	}
	if err := listener.SetDeadline(time.Now().Add(15 * time.Second)); err != nil {
		t.Fatal(err)
	}
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := conn.Close(); err != nil {
			t.Error(err)
		}
	})
	return c, conn
}

// Behavior 54: asking for a running background job's progress returns its output.
func TestSandboxBackgroundOutput(t *testing.T) {
	t.Parallel()
	const question = "Show preview progress"
	c, _ := sandboxBackground(t, question, "shell_output")
	c.sendMessage(c.path, question)
	if got := c.sandboxReply(question); !strings.Contains(got, "Preview ready") || !strings.Contains(got, "running") {
		t.Fatalf("preview output: %s", got)
	}
}

// Behavior 55: asking to stop a background job terminates the requested OS process.
func TestSandboxStopBackground(t *testing.T) {
	t.Parallel()
	const question = "Stop the preview"
	c, conn := sandboxBackground(t, question, "shell_stop")
	if err := conn.SetReadDeadline(time.Now().Add(15 * time.Second)); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil || pid <= 0 {
		t.Fatalf("invalid preview PID %q", line)
	}
	c.sendMessage(c.path, question)
	if got := c.sandboxReply(question); strings.Contains(got, "error:") {
		t.Fatal(got)
	}
	const check = `try { process.kill(Number(process.argv[1]), 0); process.exitCode = 1 }
catch (e) { if (e.code !== "ESRCH") throw e }`
	if out, err := exec.CommandContext(t.Context(), "node", "-e", check, strconv.Itoa(pid)).CombinedOutput(); err != nil {
		t.Fatalf("preview process %d still present or inaccessible: %v %s", pid, err, out)
	}
}
