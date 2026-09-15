package bridge

import (
	"context"
	"encoding/json"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

const runLogsResponseBytes = 4 << 20

type localLogSource struct {
	Run     string
	Agent   studio.AgentRunID
	After   int64
	Refresh []string
}

type localLogsQuery struct {
	Project flow.ProjectKey
	Goal    flow.GoalID
	Task    flow.TaskID
	Sources []localLogSource
}

type localLogsResult struct{ Pages []studio.RunLogPage }

func queryRunLogs(ctx context.Context, rt *bridgeRuntime, q localLogsQuery) (localLogsResult, error) {
	lanes, err := logSourceLanes(ctx, rt, q)
	if err != nil {
		return localLogsResult{}, err
	}
	out := localLogsResult{Pages: []studio.RunLogPage{}}
	remaining := runLogsResponseBytes
	for _, source := range q.Sources {
		page, err := rt.agents.store.QueryRunLogPage(ctx, lanes[source.Agent], source.Agent, source.After, source.Refresh, remaining)
		if err != nil {
			return localLogsResult{}, err
		}
		raw, err := json.Marshal(page)
		if err != nil {
			return localLogsResult{}, err
		}
		// Do not append another oversized item to an already populated response.
		if len(out.Pages) > 0 && len(raw) > remaining {
			break
		}
		out.Pages = append(out.Pages, page)
		remaining -= len(raw)
		if remaining <= 0 || page.More || page.Refreshed < len(source.Refresh) {
			break
		}
	}
	return out, nil
}

// Resolve both owner snapshots once for the entire request. A caller can select
// history, but cannot invent its Task/Node/Run binding or choose a Lane.
func logSourceLanes(ctx context.Context, rt *bridgeRuntime, q localLogsQuery) (map[studio.AgentRunID]studio.LaneRef, error) {
	if !localOwnerIdentity(string(q.Task)) || len(q.Sources) == 0 {
		return nil, errLocalJSON
	}
	f, err := rt.root.flow.QueryExecution(ctx, q.Project, q.Goal, 0, 1)
	if err != nil {
		return nil, err
	}
	s, err := rt.agents.store.QueryExecution(ctx, string(q.Project), 0, 1)
	if err != nil {
		return nil, err
	}
	runs := map[string]flow.RunHistory{}
	for _, run := range f.Runs {
		if run.Task == q.Task {
			runs[run.Run] = run
		}
	}
	agents := map[studio.AgentRunID]studio.ExecutionRun{}
	for _, agent := range s.Runs {
		agents[agent.ID] = agent
	}
	lanes := map[studio.AgentRunID]studio.LaneRef{}
	for _, source := range q.Sources {
		run, ok := runs[source.Run]
		agent := agents[source.Agent]
		if !ok || !matchesLogSource(q, source, run, agent) {
			return nil, flow.ErrNotFound
		}
		if source.After < 0 {
			return nil, errLocalJSON
		}
		if _, duplicate := lanes[source.Agent]; duplicate {
			return nil, errLocalJSON
		}
		lanes[source.Agent] = agent.Lane
	}
	return lanes, nil
}

func matchesLogSource(q localLogsQuery, source localLogSource, run flow.RunHistory, agent studio.ExecutionRun) bool {
	return agent.ID != "" && agent.NodeRun == source.Run && agent.Goal == string(q.Goal) && agent.Task == string(q.Task) && agent.Node == string(run.Node)
}
