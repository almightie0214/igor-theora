package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
)

// ReadLocalAPIConfig reads trusted host configuration, without secrets or grants
// supplied by an HTTP client. Runtime-only fields are selected by the host CLI.
func ReadLocalAPIConfig(path string) (LocalAPIConfig, error) {
	var c LocalAPIConfig
	f, err := os.Open(path)
	if err != nil {
		return c, errors.New("API configuration unavailable")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Size() > 65536 {
		return c, errors.New("API configuration exceeds 64 KiB")
	}
	d := json.NewDecoder(io.LimitReader(f, 65536))
	d.DisallowUnknownFields()
	if d.Decode(&c) != nil || d.Decode(new(any)) != io.EOF {
		return c, errors.New("invalid API configuration")
	}
	return c, nil
}

// RunWithAPI serves UI and development on the same runtime that emits Maestro's
// health protocol. The private writer delivers a new bearer for each generation.
// It is never the lifecycle output or a log. Explicit loopback bypass needs none.
func RunWithAPI(ctx context.Context, config Config, api LocalAPIConfig, logger *slog.Logger, input io.ReadCloser, output, private io.Writer) error {
	if config.ExecutionCapacity < 1 || (!api.LocalAuthBypass && private == nil) {
		return errors.New("API requires explicit capacity and private session delivery or local bypass")
	}
	open := func(ctx context.Context, c Config) (*bridgeRuntime, error) {
		return openAPIRuntime(ctx, c, api, logger, private)
	}
	return runLifecycle(ctx, config, logger, input, output, heartbeatInterval, open)
}

func openAPIRuntime(ctx context.Context, config Config, api LocalAPIConfig, logger *slog.Logger, private io.Writer) (*bridgeRuntime, error) {
	if err := validateLocalAPIConfig(api); err != nil {
		return nil, invalidConfiguration(err)
	}
	var development *DevelopmentSessionConfig
	if api.Development != nil {
		development = &DevelopmentSessionConfig{API: api, Capacity: config.ExecutionCapacity}
		if err := validateSessionConfig(*development); err != nil {
			return nil, invalidConfiguration(err)
		}
	}
	rt, err := openRuntime(ctx, config)
	if err != nil {
		return nil, err
	}
	server, token, err := serveLocalAPI(ctx, rt, api, development, nil)
	if err != nil {
		return nil, errors.Join(err, rt.Close())
	}
	rt.api = server
	if !api.LocalAuthBypass {
		err = json.NewEncoder(private).Encode(struct{ Origin, Project, Bearer string }{server.Origin, string(api.Project), token})
		if err != nil {
			return nil, errors.Join(errors.New("private API session delivery failed"), rt.Close())
		}
	}
	logger.Info("Bridge API listening", "event", "bridge_api_listening", "origin", server.Origin, "project", api.Project)
	return rt, nil
}

func (runtime *bridgeRuntime) apiFailure() <-chan error {
	if runtime.api == nil {
		return nil
	}
	return runtime.api.failed
}
