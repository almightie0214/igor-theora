package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"maps"
	"slices"
)

func legacyRunLogBatches(ctx context.Context, tx *sql.Tx, run AgentRunID, durable []RunLogBatch) ([]RunLogBatch, error) {
	hasTarget := make(map[string]bool, len(durable))
	for _, batch := range durable {
		hasTarget[batch.Dispatch+"\x00"+batch.Target+"\x00"+batch.TargetID] = true
	}
	rows, err := tx.QueryContext(ctx, `SELECT i.dispatch,COALESCE(r.evidence,i.evidence),r.dispatch IS NOT NULL FROM studio_http_intents i LEFT JOIN studio_http_responses r ON r.dispatch=i.dispatch AND r.kind='response' WHERE i.run_id=? ORDER BY i.rowid`, run)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RunLogBatch{}
	for rows.Next() {
		var dispatch string
		var raw []byte
		var response bool
		if err := rows.Scan(&dispatch, &raw, &response); err != nil {
			return nil, err
		}
		var evidence DispatchEvidence
		if err := json.Unmarshal(raw, &evidence); err != nil {
			return nil, err
		}
		for _, observations := range legacyPublicGroups(evidence, response) {
			key := dispatch + "\x00" + observations[0].Target + "\x00" + observations[0].TargetID
			if hasTarget[key] {
				continue
			}
			batch, err := snapshotBatch(run, dispatch, observations)
			if err != nil {
				return nil, err
			}
			out = append(out, batch)
		}
	}
	return out, rows.Err()
}

func legacyPublicGroups(evidence DispatchEvidence, response bool) [][]RunLogPublicObservation {
	if evidence.Invocation == nil {
		return nil
	}
	dispatchStatus := "pending"
	if response {
		dispatchStatus = publicDispatchStatus(evidence)
	}
	groups := map[string][]RunLogPublicObservation{}
	add := func(observation RunLogPublicObservation) {
		key := observation.Target + "\x00" + observation.TargetID
		groups[key] = append(groups[key], observation)
	}
	add(publicRunLogUpdate("snapshot/dispatch/"+evidence.Dispatch, evidence.Operation.Binding.Invocation, "dispatch", evidence.Dispatch, "dispatch_update", "", dispatchStatus))
	if evidence.Invocation.Request.OutputContract != "token_assessment" {
		legacyCanonicalEvents(evidence.Invocation.Request, evidence.Invocation.Events, add)
	}
	keys := slices.Sorted(maps.Keys(groups))
	out := make([][]RunLogPublicObservation, 0, len(keys))
	for _, key := range keys {
		out = append(out, groups[key])
	}
	return out
}

func legacyCanonicalEvents(request InvocationRequest, events []InvocationEvent, add func(RunLogPublicObservation)) {
	publicCalls := make(map[string]publicToolMeaning)
	for _, event := range events {
		if event.Content != nil && event.Content.Call != nil {
			if meaning, ok := admittedPublicCall(request, *event.Content.Call); ok {
				publicCalls[event.Content.Call.ID] = meaning
			}
		}
	}
	callSeen := len(publicCalls) != 0
	textBytes := map[string]int{}
	for _, event := range events {
		legacyCanonicalEvent(event, callSeen, publicCalls, textBytes, add)
	}
}

func legacyCanonicalEvent(event InvocationEvent, callSeen bool, publicCalls map[string]publicToolMeaning, textBytes map[string]int, add func(RunLogPublicObservation)) {
	if event.Kind == "delta" {
		if event.Delta != "" && callSeen {
			textBytes[event.Item] += len(event.Delta)
			add(publicTextObservation(event, event.Delta))
		}
		return
	}
	if event.Kind == "terminal" {
		if event.Terminal != nil {
			add(publicTerminalObservation(event))
		}
		return
	}
	if event.Kind != "content" || event.Content == nil {
		return
	}
	if event.Content.Kind == "text" && callSeen {
		if seen := textBytes[event.Content.ID]; seen < len(event.Content.Text) {
			add(publicTextObservation(event, event.Content.Text[seen:]))
		}
		add(publicItemObservation(event))
		return
	}
	if event.Content.Call != nil {
		if meaning, ok := publicCalls[event.Content.Call.ID]; ok {
			add(publicCallObservation(event, meaning))
		}
	}
}

func admittedPublicCall(request InvocationRequest, call InvocationToolCall) (publicToolMeaning, bool) {
	if _, err := decodeNativeTool(call); err != nil {
		return publicToolMeaning{}, false
	}
	if !slices.ContainsFunc(request.Tools, func(tool InvocationToolDefinition) bool { return tool.Name == call.Name }) {
		return publicToolMeaning{}, false
	}
	return publicToolMeaning{}, true
}

func snapshotBatch(run AgentRunID, dispatch string, observations []RunLogPublicObservation) (RunLogBatch, error) {
	target, targetID, _, constituents, err := runLogBatchIdentity(observations)
	if err != nil {
		return RunLogBatch{}, err
	}
	raw, err := json.Marshal(observations)
	if err != nil || len(raw) > MaxRunLogBatchBytes {
		return RunLogBatch{}, ErrConflict
	}
	return RunLogBatch{Run: run, Dispatch: dispatch, Target: target, TargetID: targetID, Constituents: constituents, Observations: observations, bytes: len(raw)}, nil
}
