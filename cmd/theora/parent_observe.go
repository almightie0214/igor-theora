package main

import (
	"fmt"
	"os"

	"github.com/almightie0214/igor-theora/core/engine"
	"strings"
	"time"
)

func parentIdentity(cold bool) parentState {
	state := parentState{Revision: engine.BinaryRevision(), PID: os.Getpid(), ExecutionContract: executionParentContract, Protocol: 2, Installed: engine.BinaryRevision()}
	if cold {
		state.ColdStart = state.PID
	}
	return state
}

func parentChildArgs(project string, args []string, pid int) ([]string, error) {
	if pid == 0 {
		return args, nil
	}
	state, err := readRunState(project)
	if err != nil {
		return nil, err
	}
	done, err := childColdDone(state)
	if err != nil {
		return nil, err
	}
	if done == pid {
		return args, nil
	}
	return append(append([]string(nil), args...), "--cold-start", fmt.Sprint(pid)), nil
}

func stderrEnd(data []byte) string {
	if len(data) > 8*1024 {
		data = data[len(data)-8*1024:]
	}
	return strings.ToValidUTF8(string(data), "�")
}

func (f *parentFailures) record(state *parentState, now time.Time, code int, data []byte) {
	for len(f.at) > 0 && now.Sub(f.at[0]) > 10*time.Minute {
		f.at = f.at[1:]
	}
	f.at = append(f.at, now)
	if state.RestartFailing == nil && len(f.at) < 3 {
		return
	}
	if state.RestartFailing == nil {
		state.RestartFailing = &parentRestartFailing{At: f.at[0].UTC().Format(time.RFC3339Nano), Count: len(f.at) - 1}
		state.RestartSteady = ""
	}
	state.RestartFailing.Count++
	state.RestartFailing.Exit, state.RestartFailing.Stderr = code, stderrEnd(data)
}
