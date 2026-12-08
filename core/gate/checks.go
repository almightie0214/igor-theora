package gate

import (
	"bufio"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/sandbox"
)

type CheckResult struct {
	Index       int           `json:"index"`
	NewFailures []string      `json:"new_failures,omitempty"`
	Stage       string        `json:"stage"`
	Command     string        `json:"command"`
	Exit        int           `json:"exit"`
	Stopped     string        `json:"stopped,omitempty"`
	Elapsed     time.Duration `json:"elapsed_ns"`
	Tail        string        `json:"tail"`
	Keys        []string      `json:"observed_failures,omitempty"`
	Output      string        `json:"output_file,omitempty"`
}

type CommandTime struct {
	Command string        `json:"command"`
	Elapsed time.Duration `json:"elapsed_ns"`
}

type CheckTimes struct {
	Checks     []CommandTime `json:"checks"`
	Total      time.Duration `json:"checks_total_ns"`
	Acceptance *CommandTime  `json:"acceptance,omitempty"`
}

func checkTimes(results []CheckResult) (times CheckTimes) {
	for _, c := range results {
		command := CommandTime{c.Command, c.Elapsed}
		switch c.Stage {
		case "checks":
			times.Checks = append(times.Checks, command)
			times.Total += c.Elapsed
		case "acceptance":
			times.Acceptance = &command
		}
	}
	return times
}

// Keep the original file handle across execution. Never reopen a pathname
// supplied or potentially replaced by the sandbox with harness privileges.
func (d Deps) command(ctx context.Context, w Worker, cache string, c CheckResult, base bool) (CheckResult, error) {
	name := "check-" + rand.Text() + ".log"
	root, err := os.OpenRoot(d.Workspace)
	if err != nil {
		return c, err
	}
	defer root.Close()
	capture, err := root.OpenFile(filepath.Join(filepath.Base(cache), name), os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return c, err
	}
	defer capture.Close()
	start := time.Now()
	res, err := w.Run(ctx, sandbox.Command{Line: c.Command, Stall: d.Stall, OutputFile: filepath.Join(cache, name)})
	c.Elapsed, c.Exit, c.Stopped = time.Since(start), res.Exit, res.Stopped
	if err != nil {
		return c, err
	}
	// Cancellation ends this measurement. The worker can report it as a stopped
	// command with a nil error, including for commands it never started.
	if err := ctx.Err(); err != nil {
		return c, err
	}
	// The sandbox wrote using a separate handle. Our offset is still zero.
	if base {
		info, err := capture.Stat()
		if err != nil {
			return c, err
		}
		err = c.readEvidence(capture, info.Size())
		return c, err
	}
	c.Output = filepath.Join(d.RunDir, name)
	log, err := os.OpenFile(c.Output, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		return c, err
	}
	size, copyErr := io.Copy(log, capture)
	if copyErr == nil {
		copyErr = c.readEvidence(log, size)
	}
	return c, errors.Join(copyErr, log.Close())
}

func (c *CheckResult) readEvidence(log *os.File, size int64) error {
	tail, err := io.ReadAll(io.NewSectionReader(log, max(0, size-4096), 4096))
	if err != nil {
		return err
	}
	for len(tail) > 0 && !utf8.RuneStart(tail[0]) {
		tail = tail[1:]
	}
	c.Tail = string(tail)
	if c.Exit != 0 || c.Stopped != "" {
		c.Keys, err = failureKeys(c.Command, io.NewSectionReader(log, 0, size))
	}
	return err
}

var testFailure = regexp.MustCompile(`^\s*--- FAIL: (\S+)`)
var packageResult = regexp.MustCompile(`^(FAIL|ok)\s+(\S+)`)

func failureKeys(command string, output io.Reader) ([]string, error) {
	keys := make(map[string]bool)
	var pending []string
	reader := bufio.NewReader(output)
	for {
		line, err := reader.ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		if len(line) == 0 {
			break
		}
		if m := testFailure.FindStringSubmatch(line); m != nil {
			pending = append(pending, m[1])
			continue
		}
		if m := packageResult.FindStringSubmatch(line); m != nil {
			if m[1] == "FAIL" {
				for _, test := range pending {
					keys["go:"+m[2]+"/"+test] = true
				}
			}
			pending = nil
		}
	}
	for _, test := range pending {
		keys["go:"+test] = true
	}
	if len(keys) == 0 {
		return []string{"cmd:" + command}, nil
	}
	return slices.Sorted(maps.Keys(keys)), nil
}
