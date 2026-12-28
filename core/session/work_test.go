package session

import (
	"context"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/sandbox"
)

type commandRecorder struct {
	Executor
	command sandbox.Command
}

func (e *commandRecorder) Run(_ context.Context, c sandbox.Command) (sandbox.Result, bool, error) {
	e.command = c
	return sandbox.Result{}, true, nil
}

func TestShellCommandTimeout(t *testing.T) {
	for _, tc := range []struct {
		name, role, input string
		want              time.Duration
	}{
		{"review default", "reviewer", `{"command":"echo ready"}`, 3 * time.Minute},
		{"review explicit", "reviewer", `{"command":"echo ready","timeout_seconds":1}`, time.Second},
		{"review unlimited", "reviewer", `{"command":"echo ready","timeout_seconds":0}`, 0},
		{"implementer default", "implementer", `{"command":"echo ready"}`, 0},
		{"assistant default", "assistant", `{"command":"echo ready"}`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, err := shell().parse(tc.input)
			if err != nil {
				t.Fatal(err)
			}
			s := conversation{Session: Session{Role: tc.role}}
			e := &commandRecorder{}
			s.shell(t.Context(), e, a)
			if e.command.Timeout != tc.want {
				t.Fatalf("command timeout = %s, want %s", e.command.Timeout, tc.want)
			}
		})
	}
}
