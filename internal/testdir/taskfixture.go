package testdir

import (
	"encoding/json"
	"fmt"
	"sync/atomic"

	"github.com/almightie0214/igor-theora/core/codex"
)

var serial atomic.Uint64

// TaskCall encodes alternating parameter names and values as a provider tool call.
func TaskCall(name string, fields ...any) codex.Item {
	params := map[string]any{}
	for i := 0; i < len(fields); i += 2 {
		params[fields[i].(string)] = fields[i+1]
	}
	data, err := json.Marshal(params)
	if err != nil {
		panic(err)
	}
	return codex.Item{Kind: "function_call", Name: name, CallID: fmt.Sprintf("call%d", serial.Add(1)), Arguments: string(data)}
}

// TaskReply wraps model output items in a completed provider response.
func TaskReply(items ...codex.Item) codex.Response {
	return codex.Response{Status: "completed", Items: items}
}
