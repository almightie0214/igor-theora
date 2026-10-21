package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

func consoleLogDetail(r *http.Request, s *store.Store) (consoleRow, error) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return nil, consoleInvalid(err.Error())
	}
	for _, key := range []string{"after", "attempt", "run"} {
		if _, ok := query[key]; ok {
			return nil, consoleInvalid("event cannot be combined with " + key)
		}
	}
	values := query["event"]
	if len(values) != 1 {
		return nil, consoleInvalid("event must be an integer")
	}
	seq, err := strconv.ParseInt(values[0], 10, 64)
	if err != nil {
		return nil, consoleInvalid("event must be an integer")
	}
	query.Del("event")
	copyURL := *r.URL
	copyURL.RawQuery = query.Encode()
	copyRequest := *r
	copyRequest.URL = &copyURL
	a, _, err := consoleLogArguments(&copyRequest)
	if err != nil {
		return nil, err
	}
	ref, _ := taskReference(a.values[0])
	event, err := s.TaskEvent(r.Context(), ref, seq)
	if err != nil {
		return nil, err
	}
	format := "text"
	var call consoleCall
	if event.Kind == "model_response" {
		format = "markdown"
	} else if event.Kind == "tool_call" && json.Unmarshal([]byte(event.Payload), &call) == nil {
		switch call.Name {
		case "submit", "ask_user", "escalate", "submit_review":
			format = "markdown"
		}
	}
	row := consoleRow{"seq": event.Seq, "kind": event.Kind, "text": consoleEventDetail(event), "format": format}
	if diff := consoleEditDiff(event); diff != nil {
		row["diff"] = diff
	}
	if update, ok := consoleGoalUpdateEvent(event); ok && update.Before != nil {
		row["diff_lines"] = true
	}
	return row, nil
}

// consoleGoalUpdateDiff shows the fields a Goal update changed as line diffs.
// Only the fields that really changed carry a previous value, so they decide
// which blocks appear.
func consoleGoalUpdateDiff(update consoleGoalUpdate) string {
	var blocks []string
	for _, entry := range strings.Fields(consoleUpdateOrder) {
		key, field, _ := strings.Cut(entry, "/")
		if old := update.Before[key][field]; old != nil {
			blocks = append(blocks, "## "+consoleFieldName(key, field)+"\n"+consoleFieldDiff(consoleFieldText(old), consoleFieldText(update.Changed[key][field])))
		}
	}
	var deps []string
	if json.Unmarshal(update.Changed["task"]["deps"], &deps) == nil && len(deps) > 0 {
		blocks = append(blocks, "## 선행\n+ "+strings.Join(deps, "\n+ "))
	}
	return strings.Join(blocks, "\n\n")
}

// consoleFieldDiff marks the changed lines of one field, keeping two lines of
// context around each change and an ellipsis between distant groups. A pair too
// large to align shows both complete values.
func consoleFieldDiff(old, next string) string {
	split := func(text string) []string {
		if text == "" {
			return nil
		}
		return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	}
	a, b := split(old), split(next)
	if len(a)*len(b) > 1000000 {
		return "- " + strings.Join(a, "\n- ") + "\n+ " + strings.Join(b, "\n+ ")
	}
	ops := consoleDiffOps(a, b)
	keep := make([]bool, len(ops))
	for i, op := range ops {
		if op[0] != ' ' {
			for j := max(0, i-2); j <= min(len(ops)-1, i+2); j++ {
				keep[j] = true
			}
		}
	}
	var lines []string
	for i, op := range ops {
		switch {
		case !keep[i]:
		case i > 0 && !keep[i-1]:
			lines = append(lines, "…", op)
		default:
			lines = append(lines, op)
		}
	}
	return strings.Join(lines, "\n")
}

// consoleDiffOps aligns two line lists with one longest-common-subsequence
// table; a deletion comes before the added line that replaces it.
func consoleDiffOps(a, b []string) []string {
	width := len(b) + 1
	table := make([]int32, (len(a)+1)*width)
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				table[i*width+j] = table[(i+1)*width+j+1] + 1
			} else {
				table[i*width+j] = max(table[(i+1)*width+j], table[i*width+j+1])
			}
		}
	}
	var ops []string
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		switch {
		case a[i] == b[j]:
			ops, i, j = append(ops, "  "+a[i]), i+1, j+1
		case table[(i+1)*width+j] >= table[i*width+j+1]:
			ops, i = append(ops, "- "+a[i]), i+1
		default:
			ops, j = append(ops, "+ "+b[j]), j+1
		}
	}
	for ; i < len(a); i++ {
		ops = append(ops, "- "+a[i])
	}
	for ; j < len(b); j++ {
		ops = append(ops, "+ "+b[j])
	}
	return ops
}

func consoleEditDiff(event store.Event) consoleRow {
	if event.Kind != "tool_call" {
		return nil
	}
	var call consoleCall
	if json.Unmarshal([]byte(event.Payload), &call) != nil || call.Name != "edit_file" {
		return nil
	}
	var args consoleToolArgs
	if json.Unmarshal(consoleArguments(call.Arguments), &args) != nil || args.Edits != nil {
		return nil
	}
	old, next := []rune(args.Old), []rune(args.New)
	if total := len(old) + len(next); total > 200000 {
		note := fmt.Sprintf("… %d자 더 (원문 보기)", total-200000)
		if len(old) >= 200000 {
			args.Old, args.New = string(old[:200000])+note, ""
		} else {
			args.New = string(next[:200000-len(old)]) + note
		}
	}
	return consoleRow{"path": args.Path, "old": args.Old, "new": args.New}
}

func consolePretty(raw []byte) string {
	var out bytes.Buffer
	if json.Indent(&out, raw, "", "  ") != nil {
		return string(raw)
	}
	return out.String()
}

func consoleCallDetail(payload string) string {
	var call consoleCall
	if json.Unmarshal([]byte(payload), &call) != nil {
		return consolePretty([]byte(payload))
	}
	if call.Name == "" {
		return strings.Join(call.Argv, " ")
	}
	raw := consoleArguments(call.Arguments)
	if call.Name != "edit_file" && call.Name != "write_file" && call.Name != "run" {
		return consoleArgsText(raw)
	}
	var args consoleToolArgs
	if json.Unmarshal(raw, &args) != nil {
		return consolePretty(raw)
	}
	if call.Name == "edit_file" {
		if args.Edits != nil {
			var blocks []string
			for _, edit := range args.Edits {
				blocks = append(blocks, cmp.Or(edit.Path, args.Path)+"\n\n--- old\n"+edit.Old+"\n+++ new\n"+edit.New)
			}
			return strings.Join(blocks, "\n\n")
		}
		return args.Path + "\n\n--- old\n" + args.Old + "\n+++ new\n" + args.New
	}
	if call.Name == "write_file" {
		return args.Path + "\n\n" + args.Content
	}
	return strings.Join(args.Argv, " ")
}

// consoleArgsText shows an argument object as ordered "key: value" lines. Text
// values keep their own lines unescaped; other values stay indented JSON.
func consoleArgsText(raw []byte) string {
	if !json.Valid(raw) {
		return consolePretty(raw)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	if delim, err := decoder.Token(); err != nil || delim != json.Delim('{') {
		return consolePretty(raw)
	}
	lines := []string{}
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return consolePretty(raw)
		}
		var value json.RawMessage
		if decoder.Decode(&value) != nil {
			return consolePretty(raw)
		}
		shown := consolePretty(value)
		var text *string
		if json.Unmarshal(value, &text) == nil && text != nil {
			shown = *text
		}
		if strings.Contains(shown, "\n") {
			lines = append(lines, key.(string)+":\n"+shown)
			continue
		}
		lines = append(lines, key.(string)+": "+shown)
	}
	if len(lines) == 0 {
		return consolePretty(raw)
	}
	return strings.Join(lines, "\n\n")
}

func consoleResultDetail(payload string) string {
	command, ok := consoleCommandPayload(payload)
	if !ok {
		return consoleToolOutput(payload)
	}
	text := command.text()
	if command.Stdout != "" {
		text += "\n\nstdout:\n" + command.Stdout
	}
	if command.Stderr != "" {
		text += "\n\nstderr:\n" + command.Stderr
	}
	return text
}

func consoleItemDetail(raw json.RawMessage) string {
	var item codex.Item
	if json.Unmarshal(raw, &item) != nil {
		return consolePretty(raw)
	}
	if item.Kind == "message" {
		return item.Role + ":\n" + item.Text
	}
	return item.Kind
}

func consoleAppendDetail(raw json.RawMessage) string {
	var entry struct {
		Item       json.RawMessage `json:"item"`
		Response   *int64          `json:"response"`
		Index      int             `json:"index"`
		ToolResult string          `json:"tool_result"`
	}
	if json.Unmarshal(raw, &entry) != nil {
		return consolePretty(raw)
	}
	if len(entry.Item) > 0 {
		return consoleItemDetail(entry.Item)
	}
	if entry.Response != nil {
		return fmt.Sprintf("[응답 #%d item %d]", *entry.Response, entry.Index)
	}
	if entry.ToolResult != "" {
		return "[tool_result " + entry.ToolResult + "]"
	}
	return consoleItemDetail(raw)
}

func consoleRequestDetail(payload string) string {
	var request consoleRequest
	if json.Unmarshal([]byte(payload), &request) != nil {
		return consolePretty([]byte(payload))
	}
	added := len(request.Items) + len(request.Append)
	text := fmt.Sprintf("Model %s · Effort %s · CacheKey %s\n대화 %d개 (유지 %d · 추가 %d)", request.Model, request.Effort, request.CacheKey, request.Keep+added, request.Keep, added)
	for _, raw := range request.Items {
		text += "\n\n" + consoleItemDetail(raw)
	}
	for _, raw := range request.Append {
		text += "\n\n" + consoleAppendDetail(raw)
	}
	return text
}

func consoleResponseDetail(payload string) string {
	var response codex.Response
	if json.Unmarshal([]byte(payload), &response) != nil {
		return consolePretty([]byte(payload))
	}
	messages := []string{}
	names := []string{}
	for _, item := range response.Items {
		switch item.Kind {
		case "message":
			messages = append(messages, item.Text)
		case "function_call":
			names = append(names, item.Name)
		}
	}
	if len(messages) > 0 {
		return strings.Join(messages, "\n\n")
	}
	return "호출: " + strings.Join(names, ", ")
}

// consoleEventDetail is deliberately limited to this event's payload. Request
// references remain references rather than loading another event or run.
func consoleEventDetail(event store.Event) string {
	var text string
	switch event.Kind {
	case "tool_call":
		text = consoleCallDetail(event.Payload)
	case "tool_result":
		text = consoleResultDetail(event.Payload)
	case "model_request":
		text = consoleRequestDetail(event.Payload)
	case "model_response":
		text = consoleResponseDetail(event.Payload)
	default:
		text = consolePretty([]byte(event.Payload))
	}
	if update, ok := consoleGoalUpdateEvent(event); ok && update.Before != nil {
		text = consoleGoalUpdateDiff(update)
	}
	chars := []rune(text)
	if len(chars) > 200000 {
		return string(chars[:200000]) + fmt.Sprintf("… %d자 더 (원문 보기)", len(chars)-200000)
	}
	return text
}
