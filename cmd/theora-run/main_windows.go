package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/goalloop"
)

func main() {
	model := flag.String("model", goalloop.DefaultModel, "Codex model")
	effort := flag.String("effort", goalloop.DefaultEffort, "reasoning effort")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "usage: theora-run [flags] <goal.json>")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := run(ctx, flag.Arg(0), *model, *effort)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, path, model, effort string) error {
	g, err := goalloop.Load(path)
	if err != nil {
		return err
	}
	home, err := config.HomeDir()
	if err != nil {
		return err
	}
	secrets, err := config.SecretsDir()
	if err != nil {
		return err
	}
	auth, err := codex.LoadAuth(filepath.Join(secrets, "codex-auth.json"))
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	_, err = goalloop.Run(ctx, g, goalloop.Options{
		Home: home, WorkerExe: filepath.Join(filepath.Dir(exe), "theora-worker.exe"), Model: model, Effort: effort,
		Provider: codex.NewClient(auth, codex.CodexOptions(auth)), Progress: os.Stderr,
	})
	return err
}
