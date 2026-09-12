package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/almightie0214/igor-theora/internal/bridge"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(arguments []string, stdin io.ReadCloser, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("bridge", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	dataDir := flags.String("data-dir", "", "Bridge data directory")
	spawnID := flags.String("spawn-id", "", "Maestro spawn identity")
	operatorConsole := flags.Bool("operator-console", false, "foreground local OAuth account command session")
	nodeRunConfig := flags.String("node-run-config", "", "trusted local NodeRun JSON configuration")
	developmentConfig := flags.String("development-session-config", "", "trusted local development session JSON configuration")
	sessionChannel := flags.Uint64("session-channel", 0, "inherited private pipe handle for session bearer")
	if err := flags.Parse(arguments); err != nil {
		logFailure(newLogger(stderr, ""), "parse arguments", "invalid_argument", err)
		return 2
	}
	logger := newLogger(stderr, "")
	if flags.NArg() != 0 {
		logFailure(logger, "validate arguments", "positional_argument", errors.New("positional arguments are not supported"))
		return 2
	}
	config, err := bridge.ResolveConfig(*dataDir, *spawnID)
	if err != nil {
		logFailure(logger, "resolve configuration", "invalid_configuration", err)
		return 2
	}
	logger = newLogger(stderr, config.SpawnID)
	previousLogger := slog.Default()
	slog.SetDefault(logger)
	defer slog.SetDefault(previousLogger)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *developmentConfig != "" || *sessionChannel != 0 {
		if conflictingDevelopmentMode(*operatorConsole, *nodeRunConfig, *developmentConfig) {
			logFailure(logger, "validate arguments", "conflicting_modes", errors.New("select one foreground mode with a private channel"))
			return 2
		}
		if err := runDevelopmentSession(ctx, config, *developmentConfig, *sessionChannel, stdout); err != nil {
			logFailure(logger, "development session", "development_session_failed", err)
			return 1
		}
		return 0
	}
	if *nodeRunConfig != "" {
		if *operatorConsole {
			logFailure(logger, "validate arguments", "conflicting_modes", errors.New("select one foreground mode"))
			return 2
		}
		if err := bridge.RunNodeRunFile(ctx, config, *nodeRunConfig, stdout); err != nil {
			logFailure(logger, "NodeRun", "node_run_failed", err)
			return 1
		}
		return 0
	}
	if *operatorConsole {
		if err := bridge.RunOperatorConsole(ctx, config, stdin, stdout); err != nil {
			logFailure(logger, "operator console", "operator_failed", err)
			return 1
		}
		return 0
	}
	if err := bridge.Run(ctx, config, logger, stdin, stdout); err != nil {
		logger.Error("operation failed",
			"event", "bridge_failed",
			"error", err.Error(),
			"operation", "run bridge",
			"reason", "runtime_failure",
		)
		return 1
	}
	return 0
}

func newLogger(stderr io.Writer, spawnID string) *slog.Logger {
	return slog.New(slog.NewJSONHandler(stderr, nil)).With(
		"component", "bridge",
		"pid", os.Getpid(),
		"spawn_id", spawnID,
	)
}

func logFailure(logger *slog.Logger, operation, reason string, err error) {
	logger.Error("operation failed",
		"event", "bridge_invocation_failed",
		"error", err.Error(),
		"operation", operation,
		"reason", reason,
	)
}
