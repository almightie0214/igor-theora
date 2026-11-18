package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/internal/structurecheck"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(arguments []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("structurecheck", flag.ContinueOnError)
	flags.SetOutput(stderr)
	root := flags.String("root", ".", "repository root")
	includeFiles := flags.Bool("files", false, "include per-file measurements in JSON output")
	if err := flags.Parse(arguments); err != nil {
		return writeInvocationFailure(stdout, stderr, "parse arguments", *includeFiles)
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(stderr, "structurecheck: positional arguments are not supported")
		return writeInvocationFailure(stdout, stderr, "validate arguments", *includeFiles)
	}

	result := checkWorktree(*root)
	output, err := structurecheck.RenderJSON(result, *includeFiles)
	if err != nil {
		fmt.Fprintln(stderr, "structurecheck: render report failed")
		return 2
	}
	if _, err := stdout.Write(output); err != nil {
		fmt.Fprintln(stderr, "structurecheck: write report failed")
		return 2
	}
	for _, failure := range result.OperationalFailures {
		fmt.Fprintf(stderr, "structurecheck: %s %s failed\n", failure.Kind, failure.Operation)
	}
	return structurecheck.ExitCode(result)
}

func checkWorktree(root string) structurecheck.Result {
	paths, err := gitops.WorktreeFiles(context.Background(), root)
	if err != nil {
		return structurecheck.Result{OperationalFailures: []structurecheck.OperationalFailure{{
			Kind: structurecheck.OperationalDiscovery, Operation: "list worktree files",
			Message: "could not list Git worktree files",
		}}}
	}
	return structurecheck.Check(root, paths)
}

func writeInvocationFailure(stdout, stderr io.Writer, operation string, includeFiles bool) int {
	result := structurecheck.Result{OperationalFailures: []structurecheck.OperationalFailure{{
		Kind: structurecheck.OperationalInvocation, Operation: operation,
		Message: "command invocation is invalid",
	}}}
	output, err := structurecheck.RenderJSON(result, includeFiles)
	if err != nil {
		fmt.Fprintln(stderr, "structurecheck: render invocation error failed")
		return 2
	}
	if _, err := stdout.Write(output); err != nil {
		fmt.Fprintln(stderr, "structurecheck: write invocation error failed")
	}
	return 2
}
