package engine

import (
	"context"
	"errors"
	"go/scanner"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
)

// Parser diagnostics are defects of the measured tree, not measurement outages.
func lineMeasurementFailure(ctx context.Context, a *attemptState, err error, merged bool) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var syntax scanner.ErrorList
	if !errors.As(err, &syntax) {
		return err
	}
	var output gate.Text
	output.Add("Code budget measurement: " + err.Error() + "\n")
	a.gateOutput = output.String()
	a.gateReport = gate.Report{Passed: false}
	a.result = map[string]any{"passed": false, "output": a.gateOutput}
	kind := graph.GateFailed
	if merged {
		kind = graph.MergedGateFailed
	}
	return &agent.RunError{Failure: string(kind), Cause: err}
}
