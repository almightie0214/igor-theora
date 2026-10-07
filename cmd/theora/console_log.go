package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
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
	result := []consoleRow{}
	for _, entry := range runs {
		rows := []consoleRow{}
		for _, event := range entry.Events {
			rows = append(rows, consoleEvent(event))
		}
		run := entry.Run
		result = append(result, consoleRow{"run": run.ID, "header": fmt.Sprintf("run %d %s [%s]", run.ID, runLabel(run), run.Status), "events": rows})
	}
	if a.run != 0 && len(runs) == 0 {
		return nil, consoleInvalid("run not found for selected task and attempt")
	}
	return result, nil
}

func consoleCut(text string, n int) string {
	chars := []rune(text)
	if len(chars) > n {
		return string(chars[:n]) + "…"
	}
	return text
}

func consoleEvent(event store.Event) consoleRow {
	label, text := event.Kind, consoleCut(event.Payload, 160)
	switch event.Kind {
	case "model_request":
		var req struct {
			Items, Append []json.RawMessage
			Keep          int
		}
		if json.Unmarshal([]byte(event.Payload), &req) == nil {
			label, text = "요청", fmt.Sprintf("items %d개", len(req.Items)+req.Keep+len(req.Append))
		}
	case "model_response":
		var response codex.Response
		if json.Unmarshal([]byte(event.Payload), &response) == nil {
			label, text = "응답", fmt.Sprintf("in %d / cached %d / out %d", response.Usage.Input, response.Usage.CachedInput, response.Usage.Output)
			for _, item := range response.Items {
				if item.Kind == "message" {
					text += " · " + consoleCut(item.Text, 200)
					break
				}
			}
		}
	case "tool_call":
		var call struct {
			Name      string
			Arguments json.RawMessage
			Argv      []string
		}
		if json.Unmarshal([]byte(event.Payload), &call) == nil {
			label = call.Name
			text = string(call.Arguments)
			var raw string
			if json.Unmarshal(call.Arguments, &raw) == nil {
				text = raw
			}
			if label == "" {
				label, text = "run", strings.Join(call.Argv, " ")
			}
			text = consoleCut(text, 160)
		}
	case "tool_result":
		text = consoleToolText(event.Payload)
		label, text = "결과", fmt.Sprintf("%s · %d자", consoleCut(strings.SplitN(text, "\n", 2)[0], 160), utf8.RuneCountInString(text))
	case "note":
		label, text = consoleNote(event.Payload)
	}
	return consoleRow{"seq": event.Seq, "at": event.At, "kind": event.Kind, "label": label, "text": text}
}

func consoleToolText(payload string) string {
	var fields map[string]json.RawMessage
	if json.Unmarshal([]byte(payload), &fields) != nil {
		return payload
	}
	text := ""
	for _, key := range []string{"output", "stdout", "stderr"} {
		if raw, ok := fields[key]; ok {
			var value string
			if json.Unmarshal(raw, &value) != nil {
				value = string(raw)
			}
			text += value
		}
	}
	if text == "" {
		return payload
	}
	return text
}

func consoleNote(payload string) (string, string) {
	var fields map[string]json.RawMessage
	if json.Unmarshal([]byte(payload), &fields) != nil || len(fields) == 0 {
		return "note", consoleCut(payload, 160)
	}
	keys := make([]string, 0, len(fields))
	for key := range fields {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	value := fields[keys[0]]
	var text string
	if json.Unmarshal(value, &text) == nil {
		return keys[0], consoleCut(text, 160)
	}
	// Struct decoding accepts both the store's Question/Answer fields and
	// lower-case model notes. An answer must take precedence over its question.
	var object struct{ Answer, Question, Text, Reason, Message, Summary, Action json.RawMessage }
	if json.Unmarshal(value, &object) == nil {
		for _, raw := range []json.RawMessage{object.Answer, object.Question, object.Text, object.Reason, object.Message, object.Summary, object.Action} {
			if json.Unmarshal(raw, &text) == nil && text != "" {
				return keys[0], consoleCut(text, 160)
			}
		}
	}
	return keys[0], consoleCut(string(value), 160)
}
