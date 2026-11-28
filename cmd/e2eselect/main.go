package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

type decision struct {
	Mode   string   `json:"mode"`
	Specs  []string `json:"specs,omitempty"`
	Reason string   `json:"reason,omitempty"`
}

func main() {
	os.Exit(runCLI(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}

func runCLI(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	opts, err := parseCLIArgs(args, stderr)
	if err != nil {
		return 1
	}
	res, err := selectChanges(ctx, opts)
	if err != nil {
		fmt.Fprintf(stderr, "e2eselect: %v\n", err)
		return 1
	}
	enc := json.NewEncoder(stdout)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(res.Decision); err != nil {
		fmt.Fprintf(stderr, "e2eselect: encode output: %v\n", err)
		return 1
	}
	return 0
}

type selectOptions struct {
	Root        string
	UICheck     bool
	All         bool
	ChangedFile string
}

func parseCLIArgs(args []string, stderr io.Writer) (selectOptions, error) {
	fs := flag.NewFlagSet("e2eselect", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var opts selectOptions
	fs.StringVar(&opts.Root, "root", ".", "repository root directory")
	fs.BoolVar(&opts.UICheck, "uicheck", false, "output uicheck skip/run decision")
	fs.BoolVar(&opts.All, "all", false, "select full run after validating owners.json")
	if err := fs.Parse(args); err != nil {
		return selectOptions{}, err
	}
	rest := fs.Args()
	if len(rest) > 1 {
		err := fmt.Errorf("expected at most one changed-file argument, got %d", len(rest))
		fmt.Fprintf(stderr, "e2eselect: %v\n", err)
		return selectOptions{}, err
	}
	if len(rest) == 1 {
		opts.ChangedFile = rest[0]
	}
	if !opts.All && opts.ChangedFile == "" {
		err := fmt.Errorf("changed-file argument is required unless --all is set")
		fmt.Fprintf(stderr, "e2eselect: %v\n", err)
		return selectOptions{}, err
	}
	absRoot, err := filepath.Abs(opts.Root)
	if err != nil {
		fmt.Fprintf(stderr, "e2eselect: resolve root: %v\n", err)
		return selectOptions{}, err
	}
	opts.Root = absRoot
	return opts, nil
}
