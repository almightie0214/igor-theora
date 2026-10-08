package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/engine"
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
	closed, open := []consoleRow{}, []consoleRow{}
	for _, entry := range runs {
		row := consoleLogRow(entry)
		if row["open"] == true {
			open = append(open, row)
			continue
		}
		closed = append(closed, row)
	}
	if a.run != 0 && len(runs) == 0 {
		return nil, consoleInvalid("run not found for selected task and attempt")
	}
	return append(closed, open...), nil
}

func consoleLogRow(entry store.TaskLogRun) consoleRow {
	events := []consoleRow{}
	for _, event := range entry.Events {
		events = append(events, consoleEvent(event))
	}
	run := entry.Run
	return consoleRow{
		"run":    run.ID,
		"header": fmt.Sprintf("run %d %s [%s]", run.ID, runLabel(run), run.Status),
		"open":   run.Status == "running",
		"events": events,
	}
}

func consoleCut(text string, n int) string {
	chars := []rune(text)
	if len(chars) > n {
		return string(chars[:n]) + "…"
	}
	return text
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

func consoleEvent(event store.Event) consoleRow {
	label, text := engine.BriefEventSummary(event)
	text = responseTargetPrefix(event) + text
	return consoleRow{"seq": event.Seq, "at": event.At, "kind": event.Kind, "label": label, "text": text}
}
