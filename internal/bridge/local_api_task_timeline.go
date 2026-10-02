package bridge

import (
	"context"
	"net/http"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// Timeline text is a public projection. The original input and its independent
// receipt sequence remain owned by Studio and are never used as a log cursor.
type publicTaskInput struct {
	Project, Goal, Task, Command, Body, State, Invocation      string
	RequirementsRevision, Target, TimelineSequence, RecordedAt string
	Run                                                        studio.AgentRunID
	Sequence                                                   int64
}

func publicTaskInputReceipt(r studio.TaskMessageReceipt) publicTaskInput {
	return publicTaskInput{Project: r.Project, Goal: r.Goal, Task: r.Task, Command: r.Command, Body: studio.PublicLogText(r.Body), State: r.State, Invocation: r.Invocation, RequirementsRevision: r.RequirementsRevision, Target: r.Target, TimelineSequence: formatRunLogPosition(r.TimelineSequence), RecordedAt: r.RecordedAt, Run: r.Run, Sequence: r.Sequence}
}

func taskInputLogPage(ctx context.Context, rt *bridgeRuntime, q localLogsQuery, after, through int64) ([]publicTaskInput, int64, bool, error) {
	if through == 0 {
		return []publicTaskInput{}, 0, false, nil
	}
	entries, _, err := rt.agents.store.TaskMessageTimeline(ctx, string(q.Project), string(q.Goal), string(q.Task), after, through, 32)
	if err != nil {
		return nil, after, false, err
	}
	out := make([]publicTaskInput, len(entries))
	for i, r := range entries {
		out[i] = publicTaskInputReceipt(r)
	}
	if len(entries) == 32 {
		return out, entries[len(entries)-1].TimelineSequence, true, nil
	}
	return out, through, false, nil
}

func readTaskInputSnapshot(ctx context.Context, rt *bridgeRuntime, q localLogsQuery, cut *studio.RunLogSnapshot, receipt flow.TaskLineageReceipt) (localLogsResult, error) {
	after, err := parseRunLogPosition(q.Snapshot.Inputs)
	if err != nil {
		return localLogsResult{}, errLocalJSON
	}
	inputs, next, more, err := taskInputLogPage(ctx, rt, q, after, cut.HighWater())
	if err != nil {
		return localLogsResult{}, err
	}
	out := localLogsResult{Scope: runLogScope(receipt), CoveredThrough: formatRunLogPosition(cut.HighWater()), TaskInputs: inputs, Pages: []localRunLogPage{}, Replay: localRunLogReplayPage{Batches: []localRunLogBatch{}}}
	if more {
		cursor := *q.Snapshot
		cursor.Inputs = formatRunLogPosition(next)
		out.Snapshot = &cursor
		return out, nil
	}
	candidates, issues := reconcileRunLogCandidates(receipt, cut.Candidates())
	out.Issues = issues
	return catchUpRunLogs(ctx, rt, q, receipt, candidates, &out, cut.HighWater())
}

func (h *LocalAPI) writeTaskInputReplay(w http.ResponseWriter, ctx context.Context, q localRunLogStreamQuery, after, through int64) error {
	for after < through {
		inputs, next, more, err := taskInputLogPage(ctx, h.streamRT, localLogsQuery{Project: q.Project, Goal: q.Goal, Task: q.Task}, after, through)
		if err != nil {
			return err
		}
		for _, input := range inputs {
			position, _ := parseRunLogPosition(input.TimelineSequence)
			if err = h.writeTaskInputEvent(w, q, input, position); err != nil {
				return err
			}
		}
		if !more {
			return nil
		}
		after = next
	}
	return nil
}

func mergeTaskInputReplay(out *localLogsResult, inputs []publicTaskInput, more bool) {
	through, _ := parseRunLogPosition(out.Replay.Through)
	for _, input := range inputs {
		position, _ := parseRunLogPosition(input.TimelineSequence)
		if position <= through {
			out.TaskInputs = append(out.TaskInputs, input)
		}
	}
	out.Replay.More = out.Replay.More || more
}

// Each replay page reads the Task inbox once. Its evidence cursor bounds both
// sources, so a byte-limited run page cannot skip a later Task input.
func (h *LocalAPI) writeTaskTimelineReplay(w http.ResponseWriter, q localRunLogStreamQuery, inputs []publicTaskInput, page studio.RunLogReplayPage) error {
	next := 0
	for _, batch := range page.Batches {
		for next < len(inputs) {
			position, _ := parseRunLogPosition(inputs[next].TimelineSequence)
			if position > batch.Sequence {
				break
			}
			if err := h.writeTaskInputEvent(w, q, inputs[next], position); err != nil {
				return err
			}
			next++
		}
		if err := h.writeRunLogBatch(w, q, batch); err != nil {
			return err
		}
	}
	for _, input := range inputs[next:] {
		position, _ := parseRunLogPosition(input.TimelineSequence)
		if position > page.Through {
			break
		}
		if err := h.writeTaskInputEvent(w, q, input, position); err != nil {
			return err
		}
	}
	return nil
}

func (h *LocalAPI) writeTaskInputEvent(w http.ResponseWriter, q localRunLogStreamQuery, input publicTaskInput, position int64) error {
	return writeRunLogEvent(w, "input", struct {
		Cursor string
		Input  publicTaskInput
	}{h.sealRunLogCursor(q, position), input})
}
