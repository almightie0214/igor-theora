package speech

import (
	"context"
	"errors"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"

	"github.com/almightie0214/igor-theora/core/sandbox"
)

// child is a program that holds a model, from its start to its end.
type child struct {
	stop    context.CancelFunc
	done    chan struct{} // closed when it ended
	err     error         // why it did
	cleanup error         // what was not ended of it
	ready   atomic.Bool   // it has its model, and may do nothing until it is asked for something
	tail    outputTail
}

// startChild starts a program. Before it is ready it reads a model of up to 1.6 GB, for minutes from a slow disk, so only one
// that does nothing at all for stall is ended.
func startChild(ctx context.Context, cmd *exec.Cmd, stall time.Duration) (*child, error) {
	ctx, stop := context.WithCancel(ctx)
	c := &child{stop: stop, done: make(chan struct{})}
	cmd.Stderr = &c.tail
	if cmd.Stdout == nil {
		cmd.Stdout = &c.tail
	}
	exit, err := sandbox.StartManaged(ctx, cmd, stall, &c.ready, 3*time.Second)
	if err != nil {
		stop()
		return nil, err
	}
	go func() {
		end := <-exit
		if c.err, c.cleanup = end.Err, end.Cleanup; c.err == nil {
			c.err = errors.New("exit status 0")
		}
		close(c.done)
	}()
	return c, nil
}

// said tells why something went wrong with the program, and its last words if it ever ran.
func (c *child) said(err error) string {
	if c == nil {
		return err.Error()
	}
	return err.Error() + "\n" + c.tail.String()
}

// outputTail keeps the end of what a program prints.
type outputTail struct {
	mu   sync.Mutex
	text []byte
}

func (t *outputTail) Write(b []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.text = append(t.text, b...)
	if len(t.text) > 8192 {
		t.text = append([]byte{}, t.text[len(t.text)-8192:]...)
	}
	return len(b), nil
}
func (t *outputTail) String() string { t.mu.Lock(); defer t.mu.Unlock(); return string(t.text) }
