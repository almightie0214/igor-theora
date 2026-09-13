package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"log/slog"

	"github.com/almightie0214/igor-theora/internal/bridge"
)

type supervisedAPIOptions struct {
	path           string
	capacity, port int
	bypass         bool
}

func bindSupervisedAPIOptions(flags *flag.FlagSet) *supervisedAPIOptions {
	o := &supervisedAPIOptions{}
	flags.StringVar(&o.path, "api-config", "", "trusted supervised project API configuration")
	flags.IntVar(&o.capacity, "capacity", 0, "Flow NodeRun capacity")
	flags.IntVar(&o.port, "port", 0, "IPv4 loopback API port")
	flags.BoolVar(&o.bypass, "local-no-auth", false, "explicit loopback-only authentication bypass")
	return o
}

func (o *supervisedAPIOptions) requested() bool {
	return o.path != "" || o.capacity != 0 || o.port != 0 || o.bypass
}

func runSupervisedAPI(ctx context.Context, config bridge.Config, options *supervisedAPIOptions, handle uint64, logger *slog.Logger, input io.ReadCloser, output io.Writer) error {
	if options.path == "" || options.capacity < 1 || options.bypass == (handle != 0) {
		return errors.New("supervised API requires config, capacity and either private pipe or local-no-auth")
	}
	api, err := bridge.ReadLocalAPIConfig(options.path)
	if err != nil {
		return err
	}
	config.ExecutionCapacity = options.capacity
	api.LocalAuthBypass, api.ListenPort = options.bypass, options.port
	var private io.Writer
	if !options.bypass {
		channel, err := privateSessionChannel(handle)
		if err != nil {
			return err
		}
		defer channel.Close()
		private = channel
	}
	return bridge.RunWithAPI(ctx, config, api, logger, input, output, private)
}
