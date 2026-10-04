// Package nativeprocess launches owned child processes. Windows children belong
// to a private kill-on-close Job from creation through observed child cleanup.
package nativeprocess

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
)

var ErrCleanupIncomplete = errors.New("child cleanup not confirmed")

type Cmd struct {
	*exec.Cmd
	host        *Host
	ctx         context.Context
	childFiles  []*os.File
	parentFiles []*os.File
	copies      []func() error
	drains      []chan error
	platform    commandPlatform
}

func Command(name string, args ...string) *Cmd {
	return CommandContext(context.Background(), name, args...)
}
func CommandContext(ctx context.Context, name string, args ...string) *Cmd {
	return &Cmd{Cmd: exec.Command(name, args...), ctx: ctx, host: CurrentHost()}
}
func (c *Cmd) Run() error {
	if err := c.Start(); err != nil {
		return err
	}
	return c.Wait()
}
func (c *Cmd) Output() ([]byte, error) {
	if c.Stdout != nil {
		return nil, errors.New("stdout already set")
	}
	var output bytes.Buffer
	c.Stdout = &output
	err := c.Run()
	return output.Bytes(), err
}
func (c *Cmd) CombinedOutput() ([]byte, error) {
	if c.Stdout != nil || c.Stderr != nil {
		return nil, errors.New("output already set")
	}
	var output bytes.Buffer
	c.Stdout, c.Stderr = &output, &output
	err := c.Run()
	return output.Bytes(), err
}
func (c *Cmd) StdinPipe() (io.WriteCloser, error) {
	if c.Stdin != nil {
		return nil, errors.New("stdin already set")
	}
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	c.Stdin = r
	c.childFiles = append(c.childFiles, r)
	c.parentFiles = append(c.parentFiles, w)
	return w, nil
}
func (c *Cmd) StdoutPipe() (io.ReadCloser, error) {
	if c.Stdout != nil {
		return nil, errors.New("stdout already set")
	}
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	c.Stdout = w
	c.childFiles = append(c.childFiles, w)
	c.parentFiles = append(c.parentFiles, r)
	return r, nil
}
func closeFiles(files []*os.File) {
	for _, f := range files {
		_ = f.Close()
	}
}
