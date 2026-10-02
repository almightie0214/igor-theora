package bridge

import (
	"context"
	"strconv"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

type localTaskQuery struct {
	Project flow.ProjectKey
	Goal    flow.GoalID
	Task    flow.TaskID
	Command string
	After   int64
	Limit   int
}

type localTaskMessages struct {
	Project              flow.ProjectKey
	Goal                 flow.GoalID
	Task                 flow.TaskID
	RequirementsRevision string
	Entries              []studio.TaskMessageReceipt
	Candidates           []taskInputRecipient
	Next                 int64
	More                 bool
}

func (h *LocalAPI) taskInputRoutes(rt *bridgeRuntime) {
	h.routes["/api/task/messages/submit"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c studio.TaskMessageCommand) (any, error) {
		revision, err := strconv.ParseUint(c.RequirementsRevision, 10, 64)
		if err != nil || strconv.FormatUint(revision, 10) != c.RequirementsRevision {
			return nil, errLocalJSON
		}
		if err = rt.root.flow.ValidateTaskRequirementsRevision(ctx, flow.ProjectKey(c.Project), flow.GoalID(c.Goal), flow.TaskID(c.Task), revision); err != nil {
			return nil, err
		}
		// The target is provenance, not a dispatch instruction. Its ownership is
		// checked against the original immutable graph, even after adoption.
		if c.Target != "" {
			b, err := rt.root.flow.QueryBundle(ctx, flow.ProjectKey(c.Project), flow.GoalID(c.Goal), revision)
			if err != nil {
				return nil, err
			}
			if !taskMessageTarget(b, flow.TaskID(c.Task), c.Target) {
				lineage, err := rt.root.flow.QueryTaskLineage(ctx, flow.ProjectKey(c.Project), flow.GoalID(c.Goal), flow.TaskID(c.Task))
				if err != nil {
					return nil, err
				}
				found := false
				for _, execution := range lineage.AllowedExecutions {
					if string(execution.WorkUnit) == c.Target {
						found = true
					}
				}
				if !found {
					return nil, flow.ErrNotFound
				}
			}
		}
		return rt.agents.store.SubmitTaskMessage(ctx, c)
	})}
	h.routes["/api/task/messages/target"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c studio.TaskMessageTargetCommand) (any, error) {
		old, found, err := rt.agents.store.QueryTaskMessageTarget(ctx, c)
		if err != nil || found {
			return old, err
		}
		var out studio.TaskMessageTargetReceipt
		err = rt.root.flow.WithTaskInputSelection(ctx, flow.ProjectKey(c.Project), flow.GoalID(c.Goal), flow.TaskID(c.Task), func(boundary flow.TaskInputBoundary) error {
			recipients, err := taskInputRecipients(ctx, rt.agents.store, boundary)
			if err != nil {
				return err
			}
			found := false
			for _, recipient := range recipients {
				if recipient.Target == c.Target {
					found = true
				}
			}
			if !found {
				return flow.ErrNotFound
			}
			out, err = rt.agents.store.SelectTaskMessageTarget(ctx, c)
			return err
		})
		return out, err
	})}
	h.routes["/api/task/messages/query"] = localRoute{execute: localCommand(func(ctx context.Context, q localTaskQuery) (any, error) {
		boundary, err := rt.root.flow.QueryTaskInputBoundary(ctx, q.Project, q.Goal, q.Task)
		if err != nil {
			return nil, err
		}
		out := localTaskMessages{Project: q.Project, Goal: q.Goal, Task: q.Task, RequirementsRevision: strconv.FormatUint(boundary.RequirementsRevision, 10), Next: q.After}
		out.Candidates, err = taskInputRecipients(ctx, rt.agents.store, boundary)
		if err != nil {
			return nil, err
		}
		if q.Command != "" {
			receipt, err := rt.agents.store.TaskMessage(ctx, string(q.Project), string(q.Goal), string(q.Task), q.Command)
			if err != nil {
				return nil, err
			}
			out.Entries = []studio.TaskMessageReceipt{receipt}
		} else {
			out.Entries, err = rt.agents.store.QueryTaskMessages(ctx, string(q.Project), string(q.Goal), string(q.Task), q.After, q.Limit)
			if err != nil {
				return nil, err
			}
			out.More = len(out.Entries) == q.Limit
		}
		if len(out.Entries) > 0 {
			out.Next = out.Entries[len(out.Entries)-1].Sequence
		}
		return out, nil
	})}
}

func taskMessageTarget(b flow.GoalBundle, task flow.TaskID, target string) bool {
	for _, t := range b.Tasks {
		if t.ID != task {
			continue
		}
		for _, unit := range t.Workflow.Units {
			if string(unit.ID) == target {
				return true
			}
		}
	}
	return false
}
