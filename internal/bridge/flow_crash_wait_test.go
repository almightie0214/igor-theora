package bridge

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"testing"
	"time"
)

func crashWaitConfirmsKill(killErr, waitErr error, state *os.ProcessState) bool {
	var exitErr *exec.ExitError
	if killErr != nil || !errors.As(waitErr, &exitErr) || state == nil {
		return false
	}
	return exitErr.ProcessState == state && crashStateConfirmsKill(state)
}

func TestFlowCrashNaturalExitHelper(t *testing.T) {
	if os.Getenv("THEORA_CRASH_NATURAL_EXIT") == "1" {
		os.Exit(2)
	}
}

func TestCrashWaitRejectsUnconfirmedTermination(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestFlowCrashNaturalExitHelper$")
	cmd.Env = append(os.Environ(), "THEORA_CRASH_NATURAL_EXIT=1")
	err := cmd.Run()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || cmd.ProcessState.ExitCode() != 2 {
		t.Fatalf("natural exit fixture failed: %v", err)
	}
	cases := []struct {
		name             string
		killErr, waitErr error
		state            *os.ProcessState
	}{
		{"natural exit", nil, err, cmd.ProcessState},
		{"wait infrastructure error", nil, errors.New("wait failed"), cmd.ProcessState},
		{"missing state", nil, err, nil},
		{"successful exit", nil, nil, cmd.ProcessState},
		{"kill failed", os.ErrProcessDone, err, cmd.ProcessState},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if crashWaitConfirmsKill(tc.killErr, tc.waitErr, tc.state) {
				t.Fatal("unconfirmed termination accepted as force kill")
			}
		})
	}
}
