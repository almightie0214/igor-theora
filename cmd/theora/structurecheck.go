package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
)

func structurecheck(ctx context.Context, project string, out io.Writer, logger *slog.Logger) (code int, err error) {
	scratch := filepath.Join(project, ".theora", "scratch")
	if err := os.MkdirAll(scratch, 0700); err != nil {
		return 1, err
	}
	dir, err := os.MkdirTemp(scratch, "structurecheck-")
	if err != nil {
		return 1, err
	}
	defer func() {
		err = errors.Join(err, os.RemoveAll(dir))
		if err != nil && code == 0 {
			code = 1
		}
	}()
	binary := filepath.Join(dir, "structurecheck.exe")
	for _, argv := range [][]string{{"go", "build", "-o", binary, "./cmd/structurecheck"}, {binary, "-root", "."}} {
		var stderr bytes.Buffer
		cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
		cmd.Dir, cmd.Stdout, cmd.Stderr = project, out, &stderr
		err := cmd.Run()
		if stderr.Len() > 0 {
			logger.Info("structurecheck output", "stage", "gate", "output", stderr.String())
		}
		if err != nil {
			var exit *exec.ExitError
			if errors.As(err, &exit) && exit.ExitCode() > 0 {
				return exit.ExitCode(), err
			}
			return 1, err
		}
	}
	return 0, nil
}
