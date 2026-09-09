package bridge

import (
	"context"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

type localLaneMessage struct {
	Project             flow.ProjectKey
	Goal                flow.GoalID
	Run                 string
	Agent               studio.AgentRunID
	Command, Kind, Body string
}

type localLaneMessages struct {
	Run     studio.AgentRunID
	Entries []studio.LaneMessageReceipt
	Next    int64
	More    bool
}

func (h *LocalAPI) messageRoutes(rt *bridgeRuntime) {
	h.routes["/api/run/messages/submit"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c localLaneMessage) (any, error) {
		q := localRunQuery{Project: c.Project, Goal: c.Goal, Run: c.Run, Agent: c.Agent, Limit: 1}
		lane, err := runQueryLane(ctx, rt, q)
		if err != nil {
			return nil, err
		}
		detail, err := rt.root.flow.QueryRunDetail(ctx, c.Project, c.Goal, c.Run)
		if err != nil {
			return nil, err
		}
		return rt.agents.store.SubmitLaneMessage(ctx, studio.LaneMessageCommand{Lane: lane, Run: c.Agent, Command: c.Command, Kind: c.Kind, Body: c.Body, RunClosed: detail.Run.State != "running"})
	})}
	h.routes["/api/run/messages/query"] = localRoute{execute: localCommand(func(ctx context.Context, q localRunQuery) (any, error) {
		lane, err := runQueryLane(ctx, rt, q)
		if err != nil {
			return nil, err
		}
		entries, err := rt.agents.store.QueryLaneMessages(ctx, lane, q.Agent, q.After, q.Limit)
		if err != nil {
			return nil, err
		}
		out := localLaneMessages{Run: q.Agent, Entries: entries, Next: q.After, More: len(entries) == q.Limit}
		if len(entries) > 0 {
			out.Next = entries[len(entries)-1].Sequence
		}
		return out, nil
	})}
}
