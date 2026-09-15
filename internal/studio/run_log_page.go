package studio

import (
	"context"
	"encoding/json"
	"strings"
)

// RunLogPage carries event references and their public bodies together. Bytes,
// not event counts, bound a response; a single oversized item remains indivisible.
type RunLogPage struct {
	Manifest  ExecutionRun
	Executor  string
	Events    []ExecutionEvidence
	Logs      []RunLogDetail
	Next      int64
	More      bool
	Refreshed int
}

type logPageBuilder struct {
	page          RunLogPage
	seen          map[string]bool
	bytes, budget int
}

func (s *Store) QueryRunLogPage(ctx context.Context, lane LaneRef, run AgentRunID, after int64, refresh []string, budget int) (RunLogPage, error) {
	if after < 0 || budget < 1 {
		return RunLogPage{}, ErrConflict
	}
	m, err := s.Manifest(ctx, lane, run)
	if err != nil {
		return RunLogPage{}, err
	}
	n := m.Admission.Origin.NodeRun
	if n == nil {
		return RunLogPage{}, ErrConflict
	}
	b := logPageBuilder{page: RunLogPage{Manifest: ExecutionRun{ID: run, NodeRun: n.RunID, Goal: n.Goal, Task: n.Task, Node: n.Node}, Executor: n.ExecutorKey, Next: after}, seen: map[string]bool{}, budget: budget}
	if err = s.fillLogEvents(ctx, lane, run, &b); err != nil {
		return RunLogPage{}, err
	}
	if b.page.More {
		return b.page, nil
	}
	for _, dispatch := range refresh {
		accepted, err := s.appendLogItem(ctx, lane, run, &b, nil, dispatch)
		if err != nil {
			return RunLogPage{}, err
		}
		if !accepted {
			break
		}
		b.page.Refreshed++
	}
	return b.page, nil
}

func (s *Store) fillLogEvents(ctx context.Context, lane LaneRef, run AgentRunID, b *logPageBuilder) error {
	for {
		// Database scan chunks are internal; they never cause another browser trip.
		events, err := s.QueryEvidence(ctx, lane, run, b.page.Next, MaxQueryEntries)
		if err != nil {
			return err
		}
		for _, event := range events {
			accepted, err := s.appendLogItem(ctx, lane, run, b, &event, logEventDispatch(event.Reference))
			if err != nil {
				return err
			}
			if !accepted {
				b.page.More = true
				return nil
			}
		}
		if len(events) < MaxQueryEntries {
			return nil
		}
	}
}

func logEventDispatch(reference string) string {
	if !strings.HasPrefix(reference, "dispatch/") {
		return ""
	}
	rest := strings.TrimPrefix(reference, "dispatch/")
	index := strings.LastIndex(rest, "/")
	if index < 1 {
		return ""
	}
	phase := rest[index+1:]
	if phase != "intent" && phase != "response" && phase != "usage" {
		return ""
	}
	return rest[:index]
}

func (s *Store) appendLogItem(ctx context.Context, lane LaneRef, run AgentRunID, b *logPageBuilder, event *ExecutionEvidence, dispatch string) (bool, error) {
	var log *RunLogDetail
	if dispatch != "" && !b.seen[dispatch] {
		value, err := s.QueryRunLog(ctx, lane, run, dispatch)
		if err != nil {
			return false, err
		}
		log = &value
	}
	raw, err := json.Marshal(struct {
		Event *ExecutionEvidence
		Log   *RunLogDetail
	}{event, log})
	if err != nil {
		return false, err
	}
	if b.bytes > 0 && b.bytes+len(raw) > b.budget {
		return false, nil
	}
	b.bytes += len(raw)
	if log != nil {
		b.page.Logs = append(b.page.Logs, *log)
		b.seen[dispatch] = true
	}
	if event != nil {
		b.page.Events = append(b.page.Events, *event)
		b.page.Next = event.Sequence
	}
	return true, nil
}
