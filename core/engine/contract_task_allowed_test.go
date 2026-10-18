package engine

import (
	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
)

func allowedWrites(files []string, entries []agent.Adjacent) codex.Response {
	var calls []codex.Item
	for _, file := range files {
		calls = append(calls, toolCall("write_file", map[string]any{"path": file, "content": "changed\n"}))
	}
	calls = append(calls, toolCall("submit", agent.Submit{Summary: "Change files", TestsRun: []string{}, Adjacent: entries}))
	return response(calls...)
}
