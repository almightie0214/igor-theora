package bridge

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// MaestroObservation is the read-only peer response mapped by the trusted host
// from incident.QueryProject. Bridge does not link the Maestro process/store.
type MaestroObservation struct {
	Identity       string
	Source         string
	Goal           flow.GoalID
	Task           flow.TaskID
	State          string
	AnalysisNode   flow.NodeID
	DecisionAction string `json:",omitempty"`
	DecisionState  string `json:",omitempty"`
	DecisionReason string `json:",omitempty"`
}

// ExecutionCursor is a vector, not a cross-owner transaction or command receipt.
// A reconnect always replaces snapshots; events only invalidate views and are
// deduplicated by (Project, owner, sequence). Cursors survive API session restart.
type ExecutionCursor struct {
	Project   flow.ProjectKey
	Goal      flow.GoalID
	Flow      int64
	Studio    int64
	Revisions map[string][32]byte
}

type ExecutionProjectionRequest struct {
	Project flow.ProjectKey
	Goal    flow.GoalID
	Limit   int
	Cursor  *ExecutionCursor
}

// ProjectionPart distinguishes an absent owner record from a retryable failure.
// Stale means the caller's prior snapshot could not be refreshed. Old data is not
// echoed as fresh; clients may retain it only while showing this status.
type ProjectionPart[T any] struct {
	Status    string
	Stale     bool
	Retryable bool
	Error     string
	Revision  [32]byte
	Changed   bool
	Data      *T
}

type ExecutionProjection struct {
	ObservedAt time.Time
	Cursor     ExecutionCursor
	Reset      bool
	Flow       ProjectionPart[flow.ExecutionQuery]
	Crew       ProjectionPart[crew.ConfigRevision]
	Studio     ProjectionPart[studio.ExecutionQuery]
	Maestro    ProjectionPart[[]MaestroObservation]
}

func (h *LocalAPI) executionRoutes(rt *bridgeRuntime) {
	h.runRoutes(rt)
	h.routes["/api/execution/query"] = localRoute{execute: localCommand(func(ctx context.Context, q ExecutionProjectionRequest) (any, error) {
		return h.queryExecution(ctx, rt, q)
	})}
}

func (h *LocalAPI) queryExecution(ctx context.Context, rt *bridgeRuntime, q ExecutionProjectionRequest) (ExecutionProjection, error) {
	out := ExecutionProjection{ObservedAt: time.Now().UTC()}
	if !localOwnerIdentity(string(q.Goal)) || q.Limit < 1 || q.Limit > studio.MaxQueryEntries {
		return out, errLocalJSON
	}
	previous := ExecutionCursor{Project: q.Project, Goal: q.Goal}
	if q.Cursor != nil {
		previous = *q.Cursor
	}
	if previous.Project != q.Project || previous.Goal != q.Goal || previous.Flow < 0 || previous.Studio < 0 {
		return out, errLocalJSON
	}
	out.Cursor = ExecutionCursor{Project: q.Project, Goal: q.Goal, Flow: previous.Flow, Studio: previous.Studio, Revisions: make(map[string][32]byte)}
	for key, revision := range previous.Revisions {
		out.Cursor.Revisions[key] = revision
	}
	f, err := rt.root.flow.QueryExecution(ctx, q.Project, q.Goal, previous.Flow, q.Limit)
	out.Flow = projectionPart(f, err, f.Revision, previous.Revisions["flow"])
	if err == nil {
		out.Cursor.Flow, out.Reset = f.Next, f.Reset
		out.Cursor.Revisions["flow"] = f.Revision
	}
	c, err := rt.root.crew.QueryCurrent(ctx, crew.ProjectKey(q.Project))
	out.Crew = projectionPart(c, err, projectionDigest(c), previous.Revisions["crew"])
	if err == nil {
		out.Cursor.Revisions["crew"] = out.Crew.Revision
	}
	s, err := rt.agents.store.QueryExecution(ctx, string(q.Project), previous.Studio, q.Limit)
	out.Studio = projectionPart(s, err, s.Revision, previous.Revisions["studio"])
	if err == nil {
		out.Cursor.Studio = s.Next
		out.Reset = out.Reset || s.Reset
		out.Cursor.Revisions["studio"] = s.Revision
	}
	out.Maestro = h.queryMaestro(ctx, q.Project, previous.Revisions["maestro"])
	if out.Maestro.Status == "ok" {
		out.Cursor.Revisions["maestro"] = out.Maestro.Revision
	}
	return out, nil
}

func (h *LocalAPI) queryMaestro(ctx context.Context, project flow.ProjectKey, previous [32]byte) ProjectionPart[[]MaestroObservation] {
	if h.config.MaestroQuery == nil {
		return ProjectionPart[[]MaestroObservation]{Status: "unavailable", Stale: previous != [32]byte{}, Retryable: true, Error: "Maestro query not connected"}
	}
	data, err := h.config.MaestroQuery(ctx, project)
	return projectionPart(data, err, projectionDigest(data), previous)
}

func projectionDigest(data any) [32]byte {
	raw, _ := json.Marshal(data)
	return sha256.Sum256(raw)
}

func projectionPart[T any](data T, err error, revision, previous [32]byte) ProjectionPart[T] {
	if err == nil {
		return ProjectionPart[T]{Status: "ok", Revision: revision, Changed: revision != previous, Data: &data}
	}
	status, retryable := "query_failed", true
	if errors.Is(err, flow.ErrNotFound) || errors.Is(err, sql.ErrNoRows) {
		status, retryable = "not_found", false
	}
	// Owner errors may include private paths or command payloads. Expose a stable
	// retry reason, never the raw database/provider error or optimistic empty data.
	return ProjectionPart[T]{Status: status, Stale: previous != [32]byte{}, Retryable: retryable, Error: status}
}
