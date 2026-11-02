package engine

import (
	"encoding/json"

	"github.com/almightie0214/igor-theora/core/graph"
)

func conflictResult(result any) bool {
	data, err := json.Marshal(result)
	if err != nil {
		return false
	}
	var value attemptRunResult
	return json.Unmarshal(data, &value) == nil && value.Continue != nil
}

func continuedCaptureConflict(kind graph.Failure, result any) bool {
	return (kind == graph.MergeConflict || kind == graph.ConflictUnresolved) && conflictResult(result)
}
