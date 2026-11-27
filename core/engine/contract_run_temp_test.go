package engine

import (
	"context"
	"github.com/almightie0214/igor-theora/core/gate"
)

func (runTempGate) Prepare(context.Context, string, []gate.PrepareOption, gate.Options) ([]gate.CommandResult, func() error, error) {
	return unexpectedPrepare()
}

func (g runTempGate) Run(_ context.Context, _ string, _ [][]string, opts gate.Options) (gate.Report, error) {
	return g.run(opts)
}

type runTempGate struct {
	run func(gate.Options) (gate.Report, error)
}
