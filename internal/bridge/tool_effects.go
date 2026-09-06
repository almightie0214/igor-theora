package bridge

import (
	"context"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// toolQuarantinePort preserves the admitted fence and delegates slot ownership to
// Flow. Runtime loop/restart orchestration installs this port after admission stops.
func toolQuarantinePort(root flow.Root) func(context.Context, studio.ToolQuarantine) error {
	return func(ctx context.Context, q studio.ToolQuarantine) error {
		_, err := root.Settle(ctx, flow.SettleCommand{Project: flow.ProjectKey(q.Project), CommandID: q.CommandID, ResultID: q.ResultID, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken, Class: q.Class, EffectState: q.EffectState, ReplayClass: flow.ReplayClass(q.ReplayClass)})
		return err
	}
}
