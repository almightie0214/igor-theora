package sandbox

import "sync"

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

// Done is closed once the shell has exited; Exit then holds its exit code.
func (t *Terminal) Done() <-chan struct{} { return t.done }
func (t *Terminal) Exit() int             { return t.exit }

// Close ends the shell and the processes it started, waits for its exit, and releases the terminal.
func (t *Terminal) Close() error {
	var err error
	t.close.Do(func() { err = t.release() })
	return err
}
