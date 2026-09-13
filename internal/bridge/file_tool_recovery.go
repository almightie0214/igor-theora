package bridge

import (
	"context"

	"github.com/almightie0214/igor-theora/internal/studio"
)

type localFileToolRecovery struct {
	localRunQuery
	Call           string
	OriginalDigest [32]byte
}

// The API resolves both owner identities. Confirmation itself neither releases
// Flow resources nor grants a new claim: the existing paused/waiting NodeRun
// resumes only through normal Flow admission after Studio clears its evidence fence.
func (h *LocalAPI) fileToolRecoveryRoutes(rt *bridgeRuntime) {
	h.routes["/api/run/file-tool/query"] = localRoute{execute: localCommand(func(ctx context.Context, q localFileToolRecovery) (any, error) {
		lane, err := runQueryLane(ctx, rt, q.localRunQuery)
		if err != nil {
			return nil, err
		}
		return rt.agents.store.FileToolRecovery(ctx, lane, q.Agent, q.Call)
	})}
	h.routes["/api/run/file-tool/confirm"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, q localFileToolRecovery) (any, error) {
		lane, err := runQueryLane(ctx, rt, q.localRunQuery)
		if err != nil {
			return nil, err
		}
		return rt.agents.store.ConfirmFileTool(ctx, studio.ConfirmFileToolCommand{Lane: lane, Run: q.Agent, Call: q.Call, OriginalDigest: q.OriginalDigest})
	})}
}
