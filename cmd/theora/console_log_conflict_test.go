package main

import (
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestConsoleLogMarksContinuedConflict(t *testing.T) {
	for _, tc := range []struct {
		failure   graph.Failure
		result    string
		continued bool
	}{
		{graph.MergeConflict, `{"continue":{"kind":"conflict"}}`, true},
		{graph.MergeConflict, `{}`, false},
		{graph.MergeConflict, `{"continue":null}`, false},
		{graph.GateFailed, `{"continue":{"kind":"conflict"}}`, false},
	} {
		row := consoleLogRow(store.TaskLogRun{Run: store.Run{ID: 7, Stage: "capture", Status: "failed", Failure: tc.failure, Result: tc.result}}, time.Time{})
		header := row["header"].(string)
		if strings.Contains(header, "(round로 이어감)") != tc.continued {
			t.Fatalf("header: %s", header)
		}
	}
}
