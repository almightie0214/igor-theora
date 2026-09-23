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
	api := bindSupervisedAPIOptions(flags)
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
	mode, err := executionMode(*operatorConsole, *nodeRunConfig, *developmentConfig, *sessionChannel, api.requested())
	if err != nil {
		logFailure(logger, "validate arguments", "conflicting_modes", err)
		return 2
	}
	switch mode {
	case "api":
		err = runSupervisedAPI(ctx, config, api, *sessionChannel, logger, stdin, stdout)
	case "development_session":
		err = runDevelopmentSession(ctx, config, *developmentConfig, *sessionChannel, stdout)
	case "node_run":
		err = bridge.RunNodeRunFile(ctx, config, *nodeRunConfig, stdout)
	case "operator":
		err = bridge.RunOperatorConsole(ctx, config, stdin, stdout)
	default:
		err = bridge.Run(ctx, config, logger, stdin, stdout)
	}
	if err != nil {
		if errors.Is(err, bridge.ErrInvalidConfiguration) {
			logConfigurationFailure(logger, mode, err)
			return 2
		}
		logger.Error("operation failed",
			"event", "bridge_failed",
			"error", err.Error(),
			"operation", mode,
			"reason", "runtime_failure",
		)
		return 1
	}
	return 0
}

func logConfigurationFailure(logger *slog.Logger, operation string, err error) {
	logger.Error("configuration failed",
		"event", "bridge_configuration_failed",
		"error", err.Error(),
		"operation", operation,
		"reason", "invalid_configuration",
		"configuration_owner", "bridge_configuration",
		"reevaluate_after", "configuration_change_and_maestro_restart",
	)
}

// Mode selection validates the mutually exclusive host contracts before any
// runtime is opened. A supervised API never takes the foreground shortcut.
func executionMode(operator bool, node, development string, channel uint64, api bool) (string, error) {
	if api {
		if operator || node != "" || development != "" {
			return "", errors.New("supervised API cannot use a foreground mode")
		}
		return "api", nil
	}
	if development != "" || channel != 0 {
		if conflictingDevelopmentMode(operator, node, development) {
			return "", errors.New("select one foreground mode with a private channel")
		}
		return "development_session", nil
	}
	if node != "" {
		if operator {
			return "", errors.New("select one foreground mode")
		}
		return "node_run", nil
	}
	if operator {
		return "operator", nil
	}
	return "control", nil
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
