package engine

import (
	"os"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
)

func (e *Engine) bindWebAccess(spec *agent.Spec, a *attemptState) {
	if a.task.ID == "" || a.task.GoalID == "" || a.stage == "design_review" || a.task.Status == graph.Done {
		return
	}
	switch spec.Role {
	case "implementer", "reviewer", "advisor", "cause":
	default:
		return
	}
	dir := WebCacheDir(e.deps.ProjectPath, a.task.GoalID, a.task.ID)
	if err := os.MkdirAll(dir, 0700); err != nil {
		spec.Logger.Warn("web cache unavailable", "error", err)
		return
	}
	spec.Web = &agent.WebAccess{Cache: dir, Flight: &e.web}
}
