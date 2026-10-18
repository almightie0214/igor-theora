package engine

import (
	"context"
	"github.com/almightie0214/igor-theora/core/gate"
)

func (g runTempGate) Run(_ context.Context, _ string, _ [][]string, opts gate.Options) (gate.Report, error) {
	return g.run(opts)
}

type runTempGate struct {
	run func(gate.Options) (gate.Report, error)
}
