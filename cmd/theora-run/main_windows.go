package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"

	"golang.org/x/sys/windows"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/goalloop"
	"github.com/almightie0214/igor-theora/core/provider"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/store"
)

func main() {
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "usage: theora-run <goal.json> | theora-run login <provider>")
	}
	flag.Parse()
	args := flag.Args()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	var err error
	switch {
	case len(args) == 2 && args[0] == "login":
		err = login(ctx, args[1])
	case len(args) == 1 && args[0] != "login":
		err = run(ctx, args[0])
	default:
		flag.Usage()
		stop()
		os.Exit(2)
	}
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func login(ctx context.Context, name string) error {
	dir, err := config.SecretsDir()
	if err != nil {
		return err
	}
	if p, ok := codex.ProviderByID(name); ok && p.KeyOnly {
		handle := windows.Handle(os.Stdin.Fd())
		var mode uint32
		if windows.GetConsoleMode(handle, &mode) == nil {
			if err := windows.SetConsoleMode(handle, mode&^windows.ENABLE_ECHO_INPUT); err != nil {
				return err
			}
			defer windows.SetConsoleMode(handle, mode)
		}
	}
	return provider.Login(ctx, dir, name, os.Stdin, os.Stderr)
}

func run(ctx context.Context, path string) error {
	g, err := goalloop.Load(path)
	if err != nil {
		return err
	}
	home, err := config.HomeDir()
	if err != nil {
		return err
	}
	stall, err := config.NoProgressLimit(home, sandbox.DefaultStall)
	if err != nil {
		return err
	}
	compact, err := config.CompactionPercent(home)
	if err != nil {
		return err
	}
	db, err := store.Open(home)
	if err != nil {
		return err
	}
	defer db.Close()
	roles, err := provider.Load(home, os.Stderr, nil, db)
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	_, err = goalloop.Run(ctx, g, goalloop.Options{
		Compact: compact, Stall: stall, Home: home, WorkerExe: filepath.Join(filepath.Dir(exe), "theora-worker.exe"),
		Implementer: roles.Implementer, Reviewer: roles.Reviewer, Progress: os.Stderr,
	})
	return err
}
