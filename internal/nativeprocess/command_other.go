//go:build !windows

package nativeprocess

type commandPlatform struct{ done chan struct{} }
type Host struct{}

// Non-Windows retains the existing process-group contract; no Windows Job
// parent-death guarantee is claimed for these platforms.
func OpenHost(string) (*Host, error) { return &Host{}, nil }
func (*Host) Close() error           { return nil }
func (c *Cmd) Start() error {
	err := c.Cmd.Start()
	closeFiles(c.childFiles)
	if err != nil {
		closeFiles(c.parentFiles)
		return err
	}
	c.platform.done = make(chan struct{})
	go func() {
		select {
		case <-c.ctx.Done():
			_ = c.Process.Kill()
		case <-c.platform.done:
		}
	}()
	return nil
}
func (c *Cmd) Wait() error {
	err := c.Cmd.Wait()
	if c.platform.done != nil {
		close(c.platform.done)
	}
	closeFiles(c.parentFiles)
	return err
}

func CurrentHost() *Host { return nil }
