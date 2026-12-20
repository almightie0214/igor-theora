package taskloop_test

import (
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Review commands with continuing output must still have a wall-clock limit.
func TestReviewerCommandTimeout(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"explicit", "unlimited"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := newTask(t)
			args := []any{"command", `node -e "setInterval(()=>console.log('progress'),200)"`}
			minimum, maximum := time.Second, 5*time.Second
			if mode == "explicit" {
				args = append(args, "timeout_seconds", 1)
			}
			if mode == "unlimited" {
				args = []any{"command", `node -e "setTimeout(()=>console.log('finished'),1100)"`, "timeout_seconds", 0}
			}
			command := call("shell", args...)
			var started time.Time
			f.review = testdir.Steps(
				testdir.Check(respond(command), func(codex.Request) { started = time.Now() }),
				testdir.Check(testdir.NoFindings(), func(q codex.Request) {
					got := testdir.ToolOutput(q, command.CallID)
					want := "stopped=timeout"
					if mode == "unlimited" {
						want = "exit_code=0"
					}
					if !strings.Contains(got, want) {
						t.Errorf("review command: %s", got)
					}
					if elapsed := time.Since(started); elapsed < minimum || elapsed > maximum {
						t.Errorf("review command took %s, expected %s..%s", elapsed, minimum, maximum)
					}
				}),
			)
			f.finish()
		})
	}
}
