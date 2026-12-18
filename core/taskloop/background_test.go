package taskloop_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// A completed verified command joins an existing turn. No shell_output
// request is needed to discover completion, and later polls keep the status.
func TestTaskBackgroundDelivery(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	const cmd = "echo finished-in-background"
	poll := call("shell_output", "id", 1)
	started, received := false, false
	f.impl = func(_ *http.Request, q codex.Request) (codex.Response, error) {
		if !started {
			started = true
			return respond(call("shell", "command", cmd, "background", true, "verify", true), write("document.txt", "ready")), nil
		}
		var delivered int
		for _, item := range q.Items {
			if item.Role == "user" && strings.Contains(item.Text, "[background 1 완료") && strings.Contains(item.Text, "exit_code=0") && strings.Contains(item.Text, "finished-in-background") {
				delivered++
			}
		}
		if !received && delivered == 0 {
			if len(q.Items) > 60 {
				return codex.Response{}, fmt.Errorf("no automatic completion")
			}
			return respond(call("read", "path", "document.txt")), nil
		}
		if delivered != 1 {
			t.Error("missing or duplicated background completion")
		}
		if !received {
			received = true
			return respond(poll), nil
		}
		if out := testdir.ToolOutput(q, poll.CallID); !strings.Contains(out, "exit_code=0") || strings.Contains(out, "finished-in-background") {
			t.Errorf("poll after delivery: %q", out)
		}
		return respond(done()), nil
	}
	f.review = testdir.Check(testdir.NoFindings(), func(q codex.Request) {
		if !testdir.ContainsText(q, cmd) || !testdir.ContainsText(q, "\"exit_code\":0") {
			t.Error("final review lost the verified exit")
		}
	})
	f.finish()
}
