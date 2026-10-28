package main

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func consoleEventSummary(event store.Event) (string, string) {
	if update, ok := consoleGoalUpdateEvent(event); ok {
		return consoleGoalUpdateLabel, consoleGoalUpdateText(update)
	}
	if event.Kind != "note" {
		return event.Kind, consoleCut(event.Payload, 160)
	}
	var note struct {
		Maestro string `json:"maestro"`
		Grant   *struct {
			By   string         `json:"by"`
			Over map[string]int `json:"over"`
		} `json:"line_grant"`
	}
	if json.Unmarshal([]byte(event.Payload), &note) != nil {
		return consoleNoteText(event.Payload)
	}
	if note.Maestro == "limit reached" {
		return consoleRoleName(lang.Current(), "maestro"), lang.Text(lang.Current(), "한도 도달")
	}
	if note.Grant == nil {
		return consoleNoteText(event.Payload)
	}
	var parts []string
	for key, value := range note.Grant.Over {
		parts = append(parts, fmt.Sprintf("%s +%d", key, value))
	}
	sort.Strings(parts)
	return lang.Text(lang.Current(), "줄 예산 승인"), consoleRoleName(lang.Current(), note.Grant.By) + ": " + strings.Join(parts, ", ")
}

func consoleNoteText(payload string) (string, string) {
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
