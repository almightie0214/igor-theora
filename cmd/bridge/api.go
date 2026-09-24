package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"

	"github.com/almightie0214/igor-theora/internal/bridge"
)

type supervisedAPIOptions struct {
	path           string
	capacity, port int
	bypass         bool
	maestroChannel uint64
}

func bindSupervisedAPIOptions(flags *flag.FlagSet) *supervisedAPIOptions {
	o := &supervisedAPIOptions{}
	flags.StringVar(&o.path, "api-config", "", "trusted supervised project API configuration")
	flags.IntVar(&o.capacity, "capacity", 0, "Flow NodeRun capacity")
	flags.IntVar(&o.port, "port", 0, "IPv4 loopback API port")
	flags.BoolVar(&o.bypass, "local-no-auth", false, "explicit loopback-only authentication bypass")
	flags.Uint64Var(&o.maestroChannel, "maestro-channel", 0, "inherited private Maestro peer session pipe")
	return o
}

func (o *supervisedAPIOptions) requested() bool {
	return o.path != "" || o.capacity != 0 || o.port != 0 || o.bypass || o.maestroChannel != 0
}

func runSupervisedAPI(ctx context.Context, config bridge.Config, options *supervisedAPIOptions, handle uint64, logger *slog.Logger, input io.ReadCloser, output io.Writer) error {
	if options.path == "" || options.capacity < 1 || options.bypass == (handle != 0) {
		return fmt.Errorf("%w: supervised API requires config, capacity and either private pipe or local-no-auth", bridge.ErrInvalidConfiguration)
	}
	api, err := bridge.ReadLocalAPIConfig(options.path)
	if err != nil {
		return fmt.Errorf("%w: %v", bridge.ErrInvalidConfiguration, err)
	}
	config.ExecutionCapacity = options.capacity
	api.LocalAuthBypass, api.ListenPort = options.bypass, options.port
	if options.maestroChannel != 0 {
		if options.maestroChannel == handle {
			return fmt.Errorf("%w: Maestro and UI session channels must differ", bridge.ErrInvalidConfiguration)
		}
		channel, err := privateSessionChannel(options.maestroChannel)
		if err != nil {
			return fmt.Errorf("%w: %v", bridge.ErrInvalidConfiguration, err)
		}
		defer channel.Close()
		api.MaestroSession = channel
	}
	var private io.Writer
	if !options.bypass {
		channel, err := privateSessionChannel(handle)
		if err != nil {
			return fmt.Errorf("%w: %v", bridge.ErrInvalidConfiguration, err)
		}
		defer channel.Close()
		private = channel
	}
	return bridge.RunWithAPI(ctx, config, api, logger, input, output, private)
}
