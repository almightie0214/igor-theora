package bridge

import (
	"context"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

type localResourceQuery struct {
	Project flow.ProjectKey
	After   int64
	Limit   int
}

type localResourceProjection struct {
	Project    flow.ProjectKey
	ObservedAt time.Time
	Flow       ProjectionPart[[]flow.CallResourceObservation]
	Studio     ProjectionPart[studio.RotationObservations]
}

func (h *LocalAPI) resourceRoutes(rt *bridgeRuntime) {
	h.routes["/api/resources/query"] = localRoute{admin: true, execute: localCommand(func(ctx context.Context, q localResourceQuery) (any, error) {
		if q.After < 0 || q.Limit < 1 || q.Limit > studio.MaxQueryEntries {
			return nil, errLocalJSON
		}
		out := localResourceProjection{Project: q.Project, ObservedAt: time.Now().UTC()}
		f, err := rt.root.flow.QueryCallResources(ctx, q.Project)
		out.Flow = projectionPart(f, err, projectionDigest(f), [32]byte{})
		s, err := rt.agents.store.QueryRotationObservations(ctx, studio.PolicyCaller{Principal: h.config.Principal, Administrator: h.config.Administrator}, q.After, q.Limit)
		out.Studio = projectionPart(s, err, projectionDigest(s), [32]byte{})
		return out, nil
	})}
}
