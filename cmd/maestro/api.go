package main

import "flag"

type apiOptions struct {
	path           string
	capacity, port int
	bypass         bool
	channel        uint64
}

func bindAPIOptions(flags *flag.FlagSet) *apiOptions {
	o := &apiOptions{}
	flags.StringVar(&o.path, "api-config", "", "trusted project API configuration")
	flags.IntVar(&o.capacity, "capacity", 0, "Flow NodeRun capacity")
	flags.IntVar(&o.port, "port", 0, "IPv4 loopback API port; zero chooses a free port")
	flags.BoolVar(&o.bypass, "local-no-auth", false, "explicit loopback-only authentication bypass")
	flags.Uint64Var(&o.channel, "session-channel", 0, "private output pipe receiving each Bridge generation's session")
	return o
}
