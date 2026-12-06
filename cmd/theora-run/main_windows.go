package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"

	"golang.org/x/sys/windows"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/provider"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/core/taskloop"
)

func main() {
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "usage: theora-run <task.json> | theora-run login <provider> | theora-run models [provider]")
	}
	flag.Parse()
	args := flag.Args()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := Command(ctx, args, nil, os.Stdout)
	stop()
	if err == flag.ErrHelp {
		flag.Usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func Command(ctx context.Context, args []string, client *http.Client, out io.Writer) error {
	switch {
	case len(args) > 0 && args[0] == "models" && len(args) <= 2:
		filter := ""
		if len(args) == 2 {
			filter = args[1]
		}
		return models(ctx, filter, client, out)
	case len(args) == 2 && args[0] == "login":
		return login(ctx, args[1])
	case len(args) == 1 && args[0] != "login":
		return run(ctx, args[0])
	default:
		return flag.ErrHelp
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
	g, err := taskloop.Load(path)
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
	_, err = taskloop.Run(ctx, g, taskloop.Options{
		Compact: compact, Stall: stall, Home: home, WorkerExe: filepath.Join(filepath.Dir(exe), "theora-worker.exe"),
		Store: db, Orchestrator: roles.Orchestrator, Implementer: roles.Implementer, Reviewer: roles.Reviewer, Progress: os.Stderr,
	})
	return err
}

func models(ctx context.Context, filter string, client *http.Client, out io.Writer) error {
	home, err := config.HomeDir()
	if err != nil {
		return err
	}
	db, err := store.Open(home)
	if err != nil {
		return err
	}
	defer db.Close()
	roles, err := provider.Load(home, os.Stderr, client, db)
	if err != nil {
		return err
	}
	return roles.RefreshModels(ctx, filter, out)
}
