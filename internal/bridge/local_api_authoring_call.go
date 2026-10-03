package bridge

import (
	"context"
	"database/sql"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

type localAuthoringCall struct {
	Project  flow.ProjectKey
	Case     string
	Revision uint64
	Digest   [32]byte
	Request  string
	Agent    crew.AgentID
}

func (h *LocalAPI) authoringCallRoutes(owner crew.Root, store *studio.Store) {
	h.routes["/api/authoring/call/query"] = localRoute{execute: localCommand(func(ctx context.Context, c localAuthoringCall) (any, error) {
		return store.QueryAuthoringCall(ctx, string(c.Project), h.config.Principal, c.Request)
	})}
	h.routes["/api/authoring/call/generate"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c localAuthoringCall) (any, error) {
		current, err := owner.QueryCurrent(ctx, crew.ProjectKey(c.Project))
		if err != nil {
			return nil, err
		}
		resolve := crew.ResolveRequest{Project: current.Project, Revision: current.Revision, ConfigDigest: current.Digest, Agent: c.Agent, Tools: []crew.ToolID{}}
		assignment, err := owner.ResolveAuthoring(ctx, resolve)
		if err != nil {
			return nil, err
		}
		request := studio.AuthoringCallRequest{Project: string(c.Project), Case: c.Case, Revision: c.Revision, Digest: c.Digest, Principal: h.config.Principal, Authority: h.config.AuthorityRevision, Request: c.Request, Assignment: assignment}
		// This callback is invoked inside the author's intent transaction and again
		// before transport. It resolves the actual current Crew authority each time.
		authorize := func(ctx context.Context, tx *sql.Tx) error {
			return owner.ValidateAuthoringAuthority(ctx, tx, assignment)
		}
		return studio.NewCodexExecutor(store).GenerateAuthoring(ctx, request, authorize)
	})}
}
