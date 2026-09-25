package bridge

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"strings"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

type localRunQuery struct {
	Project  flow.ProjectKey
	Goal     flow.GoalID
	Run      string
	Agent    studio.AgentRunID
	Dispatch string
	After    int64
	Step     *uint64
	Limit    int
}

func validRunLogCursorSyntax(cursor string) bool {
	position, signature, ok := strings.Cut(cursor, ".")
	if !ok || strings.Contains(signature, ".") || len(signature) != base64.RawURLEncoding.EncodedLen(sha256.Size) {
		return false
	}
	if _, err := parseRunLogPosition(position); err != nil {
		return false
	}
	_, err := base64.RawURLEncoding.DecodeString(signature)
	return err == nil
}

func (h *LocalAPI) sealRunLogCursor(q localRunLogStreamQuery, position int64) string {
	decimal := formatRunLogPosition(position)
	mac := h.runLogCursorMAC(q, decimal)
	return decimal + "." + base64.RawURLEncoding.EncodeToString(mac)
}

func (h *LocalAPI) openRunLogCursor(q localRunLogStreamQuery) (int64, bool) {
	position, signature, ok := strings.Cut(q.Cursor, ".")
	if !ok {
		return 0, false
	}
	parsed, err := parseRunLogPosition(position)
	got, decodeErr := base64.RawURLEncoding.DecodeString(signature)
	want := h.runLogCursorMAC(q, position)
	return parsed, err == nil && decodeErr == nil && len(got) == len(want) && subtle.ConstantTimeCompare(got, want) == 1
}

func (h *LocalAPI) runLogCursorMAC(q localRunLogStreamQuery, position string) []byte {
	mac := hmac.New(sha256.New, h.session.token[:])
	for _, value := range []string{string(q.Project), string(q.Goal), string(q.Task), q.Scope, position} {
		mac.Write([]byte(value))
		mac.Write([]byte{0})
	}
	return mac.Sum(nil)
}

func (h *LocalAPI) runRoutes(rt *bridgeRuntime) {
	h.streamRT = rt
	h.messageRoutes(rt)
	h.routes["/api/run/logs/query"] = localRoute{execute: localCommand(func(ctx context.Context, q localLogsQuery) (any, error) {
		return queryRunLogs(ctx, rt, q)
	})}
	h.routes["/api/run/query"] = localRoute{execute: localCommand(func(ctx context.Context, q localRunQuery) (any, error) {
		return rt.root.flow.QueryRunDetail(ctx, q.Project, q.Goal, q.Run)
	})}
	h.routes["/api/run/agent/query"] = localRoute{execute: localCommand(func(ctx context.Context, q localRunQuery) (any, error) {
		lane, err := runQueryLane(ctx, rt, q)
		if err != nil {
			return nil, err
		}
		return rt.agents.store.QueryRunDetail(ctx, lane, q.Agent, q.After, q.Limit)
	})}
	h.routes["/api/run/log/query"] = localRoute{execute: localCommand(func(ctx context.Context, q localRunQuery) (any, error) {
		lane, err := runQueryLane(ctx, rt, q)
		if err != nil {
			return nil, err
		}
		return rt.agents.store.QueryRunLog(ctx, lane, q.Agent, q.Dispatch)
	})}
	h.routes["/api/run/checkpoints/query"] = localRoute{execute: localCommand(func(ctx context.Context, q localRunQuery) (any, error) {
		lane, err := runQueryLane(ctx, rt, q)
		if err != nil {
			return nil, err
		}
		return rt.agents.store.QueryRunCheckpoints(ctx, lane, q.Agent, q.Step, q.Limit)
	})}
}

// The browser never chooses a Lane/Room or supplies a filesystem reference.
// Resolve through both owners, including exact Task/NodeRun historical identity.
func runQueryLane(ctx context.Context, rt *bridgeRuntime, q localRunQuery) (studio.LaneRef, error) {
	if q.After < 0 || q.Limit < 1 || q.Limit > studio.MaxQueryEntries {
		return studio.LaneRef{}, errLocalJSON
	}
	f, err := rt.root.flow.QueryRunDetail(ctx, q.Project, q.Goal, q.Run)
	if err != nil {
		return studio.LaneRef{}, err
	}
	s, err := rt.agents.store.QueryExecution(ctx, string(q.Project), 0, 1)
	if err != nil {
		return studio.LaneRef{}, err
	}
	for _, run := range s.Runs {
		if run.ID == q.Agent && run.NodeRun == q.Run && run.Goal == string(q.Goal) && run.Task == string(f.Run.Task) && run.Node == string(f.Run.Node) {
			return run.Lane, nil
		}
	}
	return studio.LaneRef{}, flow.ErrNotFound
}
