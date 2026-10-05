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

	"github.com/almightie0214/igor-theora/internal/consolelog"
	"github.com/almightie0214/igor-theora/internal/maestro"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stderr))
}

func run(arguments []string, stderr io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return runWithContext(ctx, arguments, stderr)
}

func runWithContext(ctx context.Context, arguments []string, stderr io.Writer) int {
	stderrSink := maestro.NewStderrSink(consolelog.Output(stderr))
	baseLogger := slog.New(slog.NewJSONHandler(stderrSink, nil)).With("component", "maestro")
	logger := baseLogger.With("pid", os.Getpid())
	flags := flag.NewFlagSet("maestro", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	bridgeBin := flags.String("bridge-bin", "", "exact Bridge binary path")
	sourceRoot := flags.String("source-root", "", "original main checkout for automatic Bridge rebuild and idle replacement")
	dataDir := flags.String("data-dir", "", "Bridge data directory")
	peerTimeout := flags.Duration("peer-request-timeout", maestro.DefaultPeerRequestTimeout, "total private Flow peer request timeout")
	api := bindAPIOptions(flags)
	if err := flags.Parse(arguments); err != nil {
		logFailure(logger, "maestro_invocation_failed", "parse arguments", "invalid_argument", err)
		return 2
	}
	if flags.NArg() != 0 {
		logFailure(logger, "maestro_invocation_failed", "validate arguments", "positional_argument", errPositionalArguments)
		return 2
	}
	if flagIsExplicitlyEmpty(flags, "bridge-bin", *bridgeBin) {
		logFailure(logger, "maestro_invocation_failed", "validate arguments", "invalid_argument", errEmptyBridgeBinary)
		return 2
	}
	if flagIsExplicitlyEmpty(flags, "data-dir", *dataDir) {
		logFailure(logger, "maestro_invocation_failed", "validate arguments", "invalid_argument", errEmptyDataDirectory)
		return 2
	}
	config, err := maestro.ResolveConfig(*bridgeBin, *dataDir, *peerTimeout)
	if err != nil {
		logFailure(logger, "maestro_configuration_failed", "resolve configuration", "invalid_configuration", err)
		return 2
	}
	config.SourceRoot = *sourceRoot
	config.API, err = maestro.ResolveAPIConfig(api.path, api.port, api.bypass, api.channel)
	if err != nil {
		logFailure(logger, "maestro_configuration_failed", "resolve API configuration", "invalid_configuration", err)
		return 2
	}
	if config.API != nil && config.API.Session != nil {
		defer config.API.Session.Close()
	}
	closePeer, err := startIncidentPeer(ctx, &config, logger)
	if err != nil {
		logFailure(logger, "maestro_configuration_failed", "open conflict peer", "invalid_configuration", err)
		return 2
	}
	defer closePeer()
	if err := maestro.Run(ctx, config, baseLogger, stderrSink); err != nil {
		logFailure(logger, "maestro_failed", "run supervisor", "internal_failure", err)
		return 1
	}
	return 0
}

var (
	errPositionalArguments = errors.New("positional arguments are not supported")
	errEmptyBridgeBinary   = errors.New("bridge binary value must not be empty")
	errEmptyDataDirectory  = errors.New("data directory value must not be empty")
)

func flagIsExplicitlyEmpty(flags *flag.FlagSet, name, value string) bool {
	if value != "" {
		return false
	}
	set := false
	flags.Visit(func(current *flag.Flag) {
		if current.Name == name {
			set = true
		}
	})
	return set
}

func logFailure(logger *slog.Logger, event, operation, reason string, err error) {
	logger.Error("operation failed",
		"event", event,
		"error", err.Error(),
		"operation", operation,
		"reason", reason,
	)
}
