package briefer

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

// Keep console and briefer log wording identical.
func EventSummary(event store.Event) (string, string) {
	code := lang.Current()
	label, text := event.Kind, briefCut(event.Payload, 160)
	switch event.Kind {
	case "model_request":
		var req struct {
			Items, Append []json.RawMessage
			Keep          int
		}
		if json.Unmarshal([]byte(event.Payload), &req) == nil {
			label, text = lang.Text(code, "요청"), fmt.Sprintf(lang.Text(code, "items %d개"), len(req.Items)+req.Keep+len(req.Append))
		}
	case "model_response":
		var response codex.Response
		if json.Unmarshal([]byte(event.Payload), &response) == nil {
			label, text = lang.Text(code, "응답"), fmt.Sprintf("in %d / cached %d / out %d", response.Usage.Input, response.Usage.CachedInput, response.Usage.Output)
			for _, item := range response.Items {
				if item.Kind == "message" {
					text += " · " + briefCut(item.Text, 200)
					break
				}
			}
		}
	case "tool_call":
		label, text = briefCallText(event.Payload)
	case "tool_result":
		if label, text, ok := briefCommandText(event.Payload); ok {
			if label != "실패" {
				label = lang.Text(code, "결과")
			}
			return label, text
		}
		text = briefToolText(event.Payload)
		label, text = lang.Text(code, "결과"), fmt.Sprintf(lang.Text(code, "%s · %d자"), briefCut(strings.SplitN(text, "\n", 2)[0], 160), utf8.RuneCountInString(text))
	case "note":
		label, text = briefNote(event.Payload)
	}
	return label, text
}

func briefCallText(payload string) (string, string) {
	var call struct {
		Name      string
		Arguments json.RawMessage
		Argv      []string
	}
	if json.Unmarshal([]byte(payload), &call) != nil {
		return "tool_call", briefCut(payload, 160)
	}
	label, text := call.Name, string(call.Arguments)
	var raw string
	if json.Unmarshal(call.Arguments, &raw) == nil {
		text = raw
	}
	if label == "" {
		label, text = "run", strings.Join(call.Argv, " ")
	}
	return label, briefCut(text, 160)
}

func briefCommandText(payload string) (string, string, bool) {
	var fields map[string]json.RawMessage
	if json.Unmarshal([]byte(payload), &fields) != nil {
		return "", "", false
	}
	var argv []*string
	var exit *int
	if json.Unmarshal(fields["Argv"], &argv) != nil || argv == nil || json.Unmarshal(fields["ExitCode"], &exit) != nil || exit == nil {
		return "", "", false
	}
	args := make([]string, len(argv))
	for i, arg := range argv {
		if arg == nil {
			return "", "", false
		}
		args[i] = *arg
	}
	label := "결과"
	if *exit != 0 {
		label = "실패"
	}
	text := fmt.Sprintf("%s · exit %d", strings.Join(args, " "), *exit)
	var duration time.Duration
	if json.Unmarshal(fields["Duration"], &duration) == nil && duration > 0 {
		text += " · " + duration.Round(time.Second).String()
	}
	if utf8.RuneCountInString(text) > 160 {
		text = briefCut(text, 159)
	}
	return label, text, true
}

func briefToolText(payload string) string {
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

func briefNote(payload string) (string, string) {
	var fields map[string]json.RawMessage
	if json.Unmarshal([]byte(payload), &fields) != nil || len(fields) == 0 {
		return "note", briefCut(payload, 160)
	}
	keys := make([]string, 0, len(fields))
	for key := range fields {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	value := fields[keys[0]]
	var text string
	if json.Unmarshal(value, &text) == nil {
		return keys[0], briefCut(text, 160)
	}
	var object struct{ Answer, Question, Text, Reason, Message, Summary, Action json.RawMessage }
	if json.Unmarshal(value, &object) == nil {
		for _, raw := range []json.RawMessage{object.Answer, object.Question, object.Text, object.Reason, object.Message, object.Summary, object.Action} {
			if json.Unmarshal(raw, &text) == nil && text != "" {
				return keys[0], briefCut(text, 160)
			}
		}
	}
	return keys[0], briefCut(string(value), 160)
}
