package main

import (
	"fmt"
	"os"

	"github.com/almightie0214/igor-theora/core/engine"
)

func parentIdentity(cold bool) parentState {
	state := parentState{Revision: engine.BinaryRevision(), PID: os.Getpid(), Installed: engine.BinaryRevision()}
	if cold {
		state.ColdStart = state.PID
	}
	return state
}

func parentChildArgs(project string, args []string, pid int) ([]string, error) {
	if pid == 0 {
		return args, nil
	}
	state, err := readEngineState()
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
