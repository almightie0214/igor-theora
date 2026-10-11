package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/store"
)

func consoleLogArguments(r *http.Request) (arguments, int64, error) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return arguments{}, 0, consoleInvalid(err.Error())
	}
	after := int64(0)
	if values, ok := query["after"]; ok {
		after, err = strconv.ParseInt(values[0], 10, 64)
		if err != nil || after < 0 || len(values) != 1 {
			return arguments{}, 0, consoleInvalid("after must be a nonnegative integer")
		}
		query.Del("after")
	}
	copyURL := *r.URL
	copyURL.Path, copyURL.RawQuery = strings.TrimPrefix(r.URL.Path, "/api"), query.Encode()
	copyRequest := *r
	copyRequest.URL = &copyURL
	a, err := uiLogArguments(&copyRequest)
	if err != nil {
		return a, after, consoleInvalid(err.Error())
	}
	return a, after, nil
}

func consoleLog(r *http.Request, s *store.Store) ([]consoleRow, error) {
	a, after, err := consoleLogArguments(r)
	if err != nil {
		return nil, err
	}
	ref, _ := taskReference(a.values[0])
	if _, err := s.Task(r.Context(), ref); err != nil {
		return nil, err
	}
	runs, err := s.TaskLog(r.Context(), ref, a.attempt, a.run, after)
	if err != nil {
		return nil, err
	}
	if a.run != 0 && len(runs) == 0 {
		return nil, consoleInvalid("run not found for selected task and attempt")
	}
	closed, open := []consoleRow{}, []consoleRow{}
	for _, row := range consoleLogRows(runs) {
		if row["open"] == true {
			open = append(open, row)
			continue
		}
		closed = append(closed, row)
	}
	return append(closed, open...), nil
}

// mergedTreeGate reports the merged tree gate (§4.3-6-2) the engine opens
// inside a merge run, using the same rule as core/engine integrationGate.
func mergedTreeGate(run store.Run) bool {
	return run.Stage == "gate" && filepath.Base(run.Worktree) == "integration"
}

// consoleLogRows returns top-level rows in run ID order. A merged tree gate
// whose parent merge run (largest smaller ID with the same attempt and round)
// is in the response is folded into the parent's gates instead.
func consoleLogRows(runs []store.TaskLogRun) []consoleRow {
	top := []consoleRow{}
	latestMerge := map[[2]int]consoleRow{}
	for _, entry := range runs {
		run, row := entry.Run, consoleLogRow(entry)
		key := [2]int{run.Attempt, run.Round}
		parent, ok := latestMerge[key]
		switch {
		case run.Stage == "merge":
			latestMerge[key] = row
		case ok && mergedTreeGate(run):
			row["header"] = fmt.Sprintf("병합 tree gate · run %d [%s]", run.ID, run.Status) + gateTargetLabel(run)
			parent["gates"] = append(parent["gates"].([]consoleRow), row)
			if run.Status == "running" && !strings.HasSuffix(parent["header"].(string), mergedGateRunning) {
				parent["header"] = parent["header"].(string) + mergedGateRunning
			}
			continue
		}
		top = append(top, row)
	}
	return top
}

const mergedGateRunning = " · 병합 tree gate 중"

func consoleLogRow(entry store.TaskLogRun) consoleRow {
	events := []consoleRow{}
	for _, event := range entry.Events {
		events = append(events, consoleEvent(event))
	}
	run := entry.Run
	header := fmt.Sprintf("run %d %s [%s]", run.ID, runLabel(run), run.Status) + gateTargetLabel(run)
	var result struct {
		Continue json.RawMessage `json:"continue"`
	}
	if run.Failure == "merge_conflict" && json.Unmarshal([]byte(run.Result), &result) == nil && len(result.Continue) > 0 && string(result.Continue) != "null" {
		header += " (round로 이어감)"
	}
	return consoleRow{
		"run":    run.ID,
		"header": header,
		"open":   run.Status == "running",
		"events": events,
		"gates":  []consoleRow{},
	}
}

func responseTargetPrefix(event store.Event) string {
	if event.Kind != "model_response" {
		return ""
	}
	var target struct{ Provider, Model, Account string }
	if json.Unmarshal([]byte(event.Payload), &target) != nil || target.Provider == "" || target.Model == "" || target.Account == "" {
		return ""
	}
	return fmt.Sprintf("%s/%s@%s ", target.Provider, target.Model, target.Account)
}

func consoleCut(text string, n int) string {
	chars := []rune(text)
	if len(chars) > n {
		return string(chars[:n-1]) + "…"
	}
	return text
}
