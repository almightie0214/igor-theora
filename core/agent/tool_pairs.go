package agent

import (
	"fmt"

	"github.com/almightie0214/igor-theora/core/codex"
)

// ToolCallPairs matches each output to the oldest outstanding occurrence of its
// provider ID. Unanswered calls and orphan outputs have no pair.
func ToolCallPairs(items []codex.Item) map[int]int {
	pending := map[string][]int{}
	paired := map[int]int{}
	for index, item := range items {
		switch item.Kind {
		case "function_call":
			pending[item.CallID] = append(pending[item.CallID], index)
		case "function_call_output":
			calls := pending[item.CallID]
			if len(calls) == 0 {
				continue
			}
			paired[index] = calls[0]
			pending[item.CallID] = calls[1:]
		}
	}
	return paired
}

func toolOutputCalls(items []codex.Item) (map[int]int, error) {
	paired := ToolCallPairs(items)
	for index := 1; index < len(items); index++ {
		item := items[index]
		if item.Kind == "function_call" && item.CallID == "" {
			return nil, fmt.Errorf("compaction call IDs must be nonempty")
		}
		if item.Kind == "function_call_output" {
			call, ok := paired[index]
			if !ok || call == 0 {
				return nil, fmt.Errorf("unpaired or duplicate tool output %q", item.CallID)
			}
		}
	}
	return paired, nil
}
