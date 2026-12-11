package sandbox

import (
	"errors"
	"sync"
)

// Terminal is a person's shell on a pseudo terminal in a folder, outside any sandbox.
// Read gives its screen output and Write types into it. When the shell exits or the
// terminal closes, every process the shell started ends with it.
type Terminal struct {
	Name string // the shell as a tab names it
	terminalSys
	done  chan struct{}
	exit  int // published by closing done
	close sync.Once
}

// ErrTerminalBusy says that something other than the shell would read what is typed now.
var ErrTerminalBusy = errors.New("셸이 아닌 프로그램이 터미널에서 돌고 있음")

// Exit is the shell's exit code, read after Close.
func (t *Terminal) Exit() int { return t.exit }

// Close ends the shell and the processes it started, waits for its exit, and releases the terminal.
func (t *Terminal) Close() error {
	var err error
	t.close.Do(func() { err = t.release() })
	return err
}
