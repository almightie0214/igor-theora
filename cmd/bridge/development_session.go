package main

import (
	"context"
	"errors"
	"io"
	"os"

	"github.com/almightie0214/igor-theora/internal/bridge"
)

func conflictingDevelopmentMode(operator bool, node, session string) bool {
	return operator || node != "" || session == ""
}

func runDevelopmentSession(ctx context.Context, config bridge.Config, path string, handle uint64, output io.Writer) error {
	channel, err := privateSessionChannel(handle)
	if err != nil {
		return err
	}
	defer channel.Close()
	return bridge.RunDevelopmentSessionFile(ctx, config, path, channel, output)
}

func privateSessionChannel(handle uint64) (*os.File, error) {
	fd := uintptr(handle)
	if handle == 0 || uint64(fd) != handle || fd == os.Stdin.Fd() || fd == os.Stdout.Fd() || fd == os.Stderr.Fd() {
		return nil, errors.New("separate inherited private pipe required")
	}
	f := os.NewFile(fd, "private-session-channel")
	if f == nil {
		return nil, errors.New("invalid private channel")
	}
	info, err := f.Stat()
	if err != nil || info.Mode()&os.ModeNamedPipe == 0 {
		f.Close()
		return nil, errors.New("session channel must be a pipe; files and consoles are denied")
	}
	return f, nil
}
