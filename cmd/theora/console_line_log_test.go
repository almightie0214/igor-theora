package main

import (
	"testing"

	"github.com/almightie0214/igor-theora/core/store"
)

func TestConsoleLineGrantSummary(t *testing.T) {
	t.Parallel()
	for _, by := range []string{"engine", "human", "maestro"} {
		row := consoleEvent(store.Event{Kind: "note", Payload: `{"line_grant":{"by":"` + by + `","reason":"auto","over":{"core_lines":86,"cmd_theora_lines":2}}}`})
		if row["label"] != "줄 예산 승인" || row["text"] != by+": cmd_theora_lines +2, core_lines +86" {
			t.Fatal(row)
		}
	}
	row := consoleEvent(store.Event{Kind: "note", Payload: `{"operator_answer":"continue"}`})
	if row["label"] != "operator_answer" || row["text"] != "continue" {
		t.Fatal(row)
	}
}
