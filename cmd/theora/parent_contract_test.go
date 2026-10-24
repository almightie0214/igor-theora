package main

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func (c *parentClock) Now() time.Time { return c.at }
func (c *parentClock) Wait(ctx context.Context, d time.Duration) error {
	c.waits = append(c.waits, d)
	c.at = c.at.Add(d)
	return ctx.Err()
}

func parentTestOptions(t *testing.T, binary string, out, stderr io.Writer) parentOptions {
	if !filepath.IsAbs(binary) {
		binary = filepath.Join(t.TempDir(), binary)
	}
	writeTestFile(t, binary, strings.Repeat("0", 40))
	return parentOptions{ui: &parentUIOptions{address: "http://127.0.0.1:0", start: func(string, string, string, string) (int, func() error, error) {
		return 0, func() error { return nil }, nil
	}}, revision: func(_ context.Context, path string) (string, error) {
		data, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		return binaryVersion(string(data))
	}, binary: binary, stdin: strings.NewReader("console input"), stdout: out, stderr: stderr, clock: &parentClock{at: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)}, logger: slog.New(slog.NewTextHandler(stderr, nil))}
}

type parentClock struct {
	clock
	at    time.Time
	waits []time.Duration
}
