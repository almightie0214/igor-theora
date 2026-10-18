// Command gatetest runs this repository's selected Go tests in two groups.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

const commandPackage = "github.com/almightie0214/igor-theora/cmd/theora"

type goCommand func([]string, io.Writer, io.Writer) error

func main() {
	os.Exit(execute(os.Args[1:], os.Stdout, os.Stderr, invokeGo))
}

func invokeGo(args []string, stdout, stderr io.Writer) error {
	// Inherit the gate's process group; the gate owns tree cancellation.
	cmd := exec.Command("go", args...)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	return cmd.Run()
}

func execute(args []string, stdout, stderr io.Writer, command goCommand) int {
	if err := run(args, stdout, stderr, command); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

func run(args []string, stdout, stderr io.Writer, command goCommand) error {
	timeout, patterns, err := arguments(args, stderr)
	if err != nil {
		return err
	}
	var listed bytes.Buffer
	if err := command(append([]string{"list", "--"}, patterns...), &listed, stderr); err != nil {
		return fmt.Errorf("go list: %w", err)
	}
	seen := make(map[string]bool)
	var rest, cmd []string
	for _, pkg := range strings.Fields(listed.String()) {
		if seen[pkg] {
			continue
		}
		seen[pkg] = true
		if pkg == commandPackage {
			cmd = append(cmd, pkg)
		} else {
			rest = append(rest, pkg)
		}
	}
	if len(seen) == 0 {
		return fmt.Errorf("go list: no packages selected")
	}
	for _, group := range [][]string{rest, cmd} {
		if len(group) == 0 {
			continue
		}
		argv := append([]string{"test"}, group...)
		argv = append(argv, "-count=1", "-timeout="+timeout.String())
		fmt.Fprintf(stdout, "%s start argv=%q\n", time.Now().Format(time.RFC3339Nano), append([]string{"go"}, argv...))
		err := command(argv, stdout, stderr)
		code := 0
		if err != nil {
			code = -1
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				code = exit.ExitCode()
			}
		}
		fmt.Fprintf(stdout, "%s end exit=%d argv=%q\n", time.Now().Format(time.RFC3339Nano), code, append([]string{"go"}, argv...))
		if err != nil {
			return fmt.Errorf("go test: %w", err)
		}
	}
	return nil
}

func arguments(args []string, stderr io.Writer) (time.Duration, []string, error) {
	flags := flag.NewFlagSet("gatetest", flag.ContinueOnError)
	flags.SetOutput(stderr)
	timeout := flags.Duration("timeout", 0, "positive per-package test timeout (required)")
	// --all normally arrives from core/gate as ./...; also accept it directly.
	args = append([]string(nil), args...)
	for i, arg := range args {
		if arg == "--all" {
			args[i] = "./..."
		}
	}
	if err := flags.Parse(args); err != nil {
		return 0, nil, err
	}
	if *timeout <= 0 {
		return 0, nil, fmt.Errorf("timeout must be positive")
	}
	patterns := flags.Args()
	if len(patterns) == 0 {
		return 0, nil, fmt.Errorf("at least one package argument is required")
	}
	for _, pattern := range patterns {
		if pattern == "" || strings.HasPrefix(pattern, "-") {
			return 0, nil, fmt.Errorf("invalid package argument %q", pattern)
		}
	}
	return *timeout, patterns, nil
}
