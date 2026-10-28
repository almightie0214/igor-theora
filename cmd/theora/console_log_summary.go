package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

type consoleCall struct {
	Name      string
	CallID    string `json:"call_id"`
	Arguments json.RawMessage
	Argv      []string
}

type consoleToolArgs struct {
	Path, Pattern, Old, New, Content, Summary, Question string
	Offset, Limit                                       int
	Paths                                               []string
	Argv                                                []string
	CallID                                              string `json:"call_id"`
	From, To, Verdict, Name, Reason                     string
	Findings                                            []struct{ Severity string }
	Edits                                               []struct{ Path, Old, New string }
}

func consoleArguments(raw json.RawMessage) json.RawMessage {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return json.RawMessage(text)
	}
	return raw
}

func consoleLines(text string) int {
	if text == "" {
		return 0
	}
	return strings.Count(strings.TrimSuffix(text, "\n"), "\n") + 1
}

func consoleCallSummary(payload string) (string, string) {
	var call consoleCall
	if json.Unmarshal([]byte(payload), &call) != nil {
		return "tool_call", payload
	}
	if call.Name == "" {
		return "run", strings.Join(call.Argv, " ")
	}
	raw := consoleArguments(call.Arguments)
	var args consoleToolArgs
	if json.Unmarshal(raw, &args) != nil {
		return call.Name, string(raw)
	}
	return call.Name, consoleArgsSummary(call.Name, args, string(raw))
}

func consoleArgsSummary(name string, args consoleToolArgs, text string) string {
	switch name {
	case "read_file":
		text = consoleReadRange(consoleReadPaths(args), args.Offset, args.Limit)
	case "read_output":
		text = consoleReadRange(args.CallID, args.Offset, args.Limit)
	case "diff":
		text = consoleDiffSummary(args)
	case "submit_review":
		text = consoleReviewSummary(args, text)
	case "skill":
		text = args.Name
	case "list_dir", "delete_file":
		text = args.Path
	case "search":
		text = args.Pattern
		if args.Path != "" {
			text += " · " + args.Path
		}
	case "write_file":
		text = fmt.Sprintf(lang.Text(lang.Current(), "%s · %d줄"), args.Path, consoleLines(args.Content))
	case "edit_file":
		path, removed, added := consoleEditCounts(args)
		text = fmt.Sprintf(lang.Text(lang.Current(), "%s · −%d +%d줄"), path, removed, added)
	case "run":
		text = strings.Join(args.Argv, " ")
	case "escalate":
		text = args.To + " · " + strings.SplitN(args.Reason, "\n", 2)[0]
	case "submit":
		text = strings.SplitN(args.Summary, "\n", 2)[0]
	case "ask_user":
		text = args.Question
	}
	return text
}

func consoleEditCounts(args consoleToolArgs) (string, int, int) {
	if args.Edits == nil {
		return args.Path, consoleLines(args.Old), consoleLines(args.New)
	}
	paths, seen, removed, added := []string{}, map[string]bool{}, 0, 0
	for _, edit := range args.Edits {
		if path := cmp.Or(edit.Path, args.Path); !seen[path] {
			paths = append(paths, path)
			seen[path] = true
		}
		removed += consoleLines(edit.Old)
		added += consoleLines(edit.New)
	}
	return strings.Join(paths, ", "), removed, added
}

func consoleReadPaths(args consoleToolArgs) string {
	if args.Paths == nil {
		return args.Path
	}
	paths, seen := []string{}, map[string]bool{}
	for _, path := range args.Paths {
		if !seen[path] {
			paths = append(paths, path)
			seen[path] = true
		}
	}
	return strings.Join(paths, ", ")
}

func consoleReadRange(text string, start, count int) string {
	if start == 0 && count == 0 {
		return text
	}
	if start == 0 {
		start = 1
	}
	if count == 0 {
		count = 200
	}
	return text + fmt.Sprintf(":%d-%d", start, start+count-1)
}

func consoleDiffSummary(args consoleToolArgs) string {
	from, to := args.From, args.To
	if from == "" {
		from = "base"
	}
	if to == "" {
		to = "candidate"
	}
	text := from + ".." + to
	if args.Path != "" {
		text += " · " + args.Path
	}
	return text
}

func consoleReviewSummary(args consoleToolArgs, text string) string {
	switch args.Verdict {
	case "pass":
		text = lang.Text(lang.Current(), "통과")
	case "changes_requested":
		blocking := 0
		for _, finding := range args.Findings {
			if finding.Severity == "blocking" {
				blocking++
			}
		}
		text = fmt.Sprintf(lang.Text(lang.Current(), "변경 요청 · blocking %d"), blocking)
	default:
		return text
	}
	if first := strings.SplitN(args.Summary, "\n", 2)[0]; first != "" {
		text += " · " + first
	}
	return text
}

type consoleCommand struct {
	Argv           []string
	Exit           int
	Duration       time.Duration
	Stdout, Stderr string
	Gate           bool
}

func consoleCommandPayload(payload string) (consoleCommand, bool) {
	var fields map[string]json.RawMessage
	if json.Unmarshal([]byte(payload), &fields) != nil {
		return consoleCommand{}, false
	}
	command := consoleCommand{}
	argvKey, exitKey := "argv", "exit_code"
	if _, ok := fields["Argv"]; ok {
		command.Gate = true
		argvKey, exitKey = "Argv", "ExitCode"
	}
	var argv []*string
	var exit *int
	if json.Unmarshal(fields[argvKey], &argv) != nil || argv == nil || json.Unmarshal(fields[exitKey], &exit) != nil || exit == nil {
		return command, false
	}
	command.Argv = make([]string, len(argv))
	for i, arg := range argv {
		if arg == nil {
			return command, false
		}
		command.Argv[i] = *arg
	}
	command.Exit = *exit
	if command.Gate {
		_ = json.Unmarshal(fields["Duration"], &command.Duration)
		var stdout, stderr []byte
		_ = json.Unmarshal(fields["Stdout"], &stdout)
		_ = json.Unmarshal(fields["Stderr"], &stderr)
		command.Stdout, command.Stderr = string(stdout), string(stderr)
	} else {
		_ = json.Unmarshal(fields["stdout"], &command.Stdout)
		_ = json.Unmarshal(fields["stderr"], &command.Stderr)
	}
	return command, true
}

func (command consoleCommand) text() string {
	text := fmt.Sprintf("%s · exit %d", strings.Join(command.Argv, " "), command.Exit)
	if command.Duration > 0 {
		text += " · " + command.Duration.Round(time.Second).String()
	}
	return text
}

func consoleToolOutput(payload string) string {
	var fields map[string]json.RawMessage
	if json.Unmarshal([]byte(payload), &fields) != nil {
		return payload
	}
	parts := []string{}
	for _, key := range []string{"output", "stdout", "stderr"} {
		if raw, ok := fields[key]; ok {
			var text string
			if json.Unmarshal(raw, &text) != nil {
				text = string(raw)
			}
			parts = append(parts, text)
		}
	}
	if len(parts) == 0 {
		return payload
	}
	return strings.Join(parts, "")
}

func consoleResultSummary(payload string) (string, string, string) {
	if command, ok := consoleCommandPayload(payload); ok {
		label, tone := lang.Text(lang.Current(), "결과"), "ok"
		if command.Exit != 0 {
			label, tone = "실패", "error"
		}
		text := fmt.Sprintf("exit %d", command.Exit)
		if command.Gate {
			text = command.text()
		}
		return label, text, tone
	}
	output := consoleToolOutput(payload)
	lines := strings.Split(strings.TrimSuffix(output, "\n"), "\n")
	if text, tone, found := consoleFailureSummary(lines, payload); found {
		return lang.Text(lang.Current(), "결과"), text, tone
	}
	// The agent's exit trailer may be followed by a multi-line command error.
	for i := len(lines) - 1; i >= 0; i-- {
		line := lines[i]
		if !strings.HasPrefix(line, "[exit ") || !strings.HasSuffix(line, "]") {
			continue
		}
		exit, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(line, "[exit "), "]"))
		if err != nil {
			continue
		}
		tone := "ok"
		if exit != 0 || i < len(lines)-1 {
			tone = "error"
		}
		return lang.Text(lang.Current(), "결과"), fmt.Sprintf(lang.Text(lang.Current(), "exit %d · %d줄"), exit, consoleLines(strings.Join(lines[:i], "\n"))), tone
	}
	if consoleLines(output) <= 1 && utf8.RuneCountInString(output) <= 60 {
		return lang.Text(lang.Current(), "결과"), strings.TrimSuffix(output, "\n"), "ok"
	}
	return lang.Text(lang.Current(), "결과"), fmt.Sprintf(lang.Text(lang.Current(), "%d줄 · %d자"), consoleLines(output), utf8.RuneCountInString(output)), "ok"
}

// A partial batch failure names its count so it does not read as the whole call failing.
func consoleFailureSummary(lines []string, payload string) (string, string, bool) {
	for _, line := range lines {
		if !strings.HasPrefix(line, "tool_error:") && !strings.HasPrefix(line, "tool_denied:") {
			continue
		}
		if items, failed, ok := consoleBatchCounts(payload); ok && failed > 0 && failed < items {
			return fmt.Sprintf(lang.Text(lang.Current(), "실패 %d/%d · %s"), failed, items, consoleCut(line, 120)), "error", true
		}
		return consoleCut(line, 120), "error", true
	}
	return "", "", false
}

// A result without both counts has no batch structure to show.
func consoleBatchCounts(payload string) (int, int, bool) {
	var value struct {
		Items  *int `json:"items"`
		Failed *int `json:"failed"`
	}
	if json.Unmarshal([]byte(payload), &value) != nil || value.Items == nil || value.Failed == nil {
		return 0, 0, false
	}
	return *value.Items, *value.Failed, true
}

type consoleRequest struct {
	Model, Effort, CacheKey string
	Keep                    int
	Items, Append           []json.RawMessage
	Refresh                 bool
}

func consoleNumber(n int) string {
	text := strconv.Itoa(n)
	for i := len(text) - 3; i > 0; i -= 3 {
		text = text[:i] + "," + text[i:]
	}
	return text
}

func consoleModelName(response codex.Response) string {
	return fmt.Sprintf("%s/%s@%s", response.Provider, response.Model, response.Account)
}

func consoleServed(response codex.Response) []string {
	if response.Model == "" {
		return nil
	}
	names := append([]string(nil), response.Served...)
	var keys []string
	for key := range response.ModelHeaders {
		if strings.EqualFold(key, "OpenAI-Model") {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	for _, key := range keys {
		names = append(names, response.ModelHeaders[key]...)
	}
	var served []string
	seen := map[string]bool{}
	for _, name := range names {
		if name != "" && name != response.Model && !seen[name] {
			served = append(served, name)
			seen[name] = true
		}
	}
	return served
}

func consoleModelFields(row consoleRow, payload string) string {
	var response codex.Response
	decodeErr := json.Unmarshal([]byte(payload), &response)
	var judged struct {
		Usage struct{ Input, CachedInput, Output *int }
		Cache struct {
			PrevInput      *int
			PrevInputKnown *bool
		}
	}
	if err := json.Unmarshal([]byte(payload), &judged); err != nil {
		decodeErr = err
	}
	previous := 0
	if judged.Cache.PrevInput != nil {
		previous = *judged.Cache.PrevInput
	}
	values := [4]*int{judged.Usage.Input, judged.Usage.CachedInput, judged.Usage.Output, judged.Cache.PrevInput}
	row["model"] = consoleModelName(response)
	if decodeErr != nil || !consoleUsageConsistent(response.Usage.Known, judged.Cache.PrevInputKnown, values) {
		row["usage"], row["usage_title"] = "—", consoleRateReason("invalid")
	} else {
		row["usage"], row["usage_title"] = consoleUsageText(response, previous, judged.Cache.PrevInputKnown)
	}
	if served := consoleServed(response); len(served) > 0 {
		row["served"], row["requested_model"] = served, response.Model
	}
	if response.Refresh {
		row["refresh"] = true
		return ""
	}
	calls, message := 0, ""
	for _, item := range response.Items {
		if item.Kind == "function_call" {
			calls++
		}
		if item.Kind == "message" && item.Text != "" && message == "" {
			message = consoleCut(strings.SplitN(item.Text, "\n", 2)[0], 160)
		}
	}
	row["calls"], row["message"] = calls, message
	return message
}

func consoleUsageConsistent(known *codex.UsageKnown, previousKnown *bool, values [4]*int) bool {
	flags := [4]bool{}
	if known != nil {
		flags = [4]bool{known.Input, known.CachedInput, known.Output, false}
	}
	flags[3] = previousKnown != nil && *previousKnown
	for i, confirmed := range flags {
		if confirmed && values[i] == nil {
			return false
		}
	}
	return true
}

func consoleUsageText(response codex.Response, previous int, previousKnown *bool) (string, string) {
	code, u := lang.Current(), response.Usage
	input, cached, output := store.UsageRateValue{Value: u.Input}, store.UsageRateValue{Value: u.CachedInput}, store.UsageRateValue{Value: u.Output}
	if u.Known != nil {
		input.Known, cached.Known, output.Known = &u.Known.Input, &u.Known.CachedInput, &u.Known.Output
	}
	prev := store.UsageRateValue{Value: previous, Known: previousKnown}
	hit, reuse := store.CacheHit(input, cached), store.CacheReuse(cached, prev)
	if hit.Reason == "invalid" {
		reuse = hit
	}
	if response.Refresh {
		reuse = store.CacheRate{Reason: "excluded"}
	}
	inputText := consoleUsageValue(input, false)
	if input.Known != nil && *input.Known && input.Value >= 10000 {
		inputText = strconv.Itoa(int(math.Round(float64(input.Value)/1000))) + "k"
	}
	usage := fmt.Sprintf(lang.Text(code, "입력 %s · 히트 %s · 재사용 %s · 출력 %s"), inputText,
		consoleRateText(hit, 1), consoleRateText(reuse, 0), consoleUsageValue(output, false))
	title := fmt.Sprintf(lang.Text(code, "입력 %s · 캐시 읽기 %s · 직전 입력 %s · 출력 %s"), consoleUsageValue(input, true),
		consoleUsageValue(cached, true), consoleUsageValue(prev, true), consoleUsageValue(output, true))
	title += " · " + fmt.Sprintf(lang.Text(code, "히트 %s (캐시 읽기 / 전체 입력) · 재사용 %s (캐시 읽기 / 직전 입력, 최대 100%%)"),
		consoleRateText(hit, 1), consoleRateText(reuse, 0))
	for _, entry := range []struct{ label, reason string }{{"히트", hit.Reason}, {"재사용", reuse.Reason}} {
		if entry.reason != "" {
			title += " · " + lang.Text(code, entry.label) + ": " + consoleRateReason(entry.reason)
		}
	}
	return usage, title
}

func consoleUsageValue(value store.UsageRateValue, recorded bool) string {
	reason := ""
	switch {
	case value.Value < 0:
		reason = "invalid"
	case value.Known == nil:
		reason = "unknown"
	case !*value.Known:
		reason = "missing"
	}
	if reason == "" {
		return consoleNumber(value.Value)
	}
	if recorded {
		return consoleNumber(value.Value) + " (" + consoleRateReason(reason) + ")"
	}
	return "—"
}

func consoleRateReason(reason string) string {
	key := map[string]string{"unknown": "제공 여부 미확인", "missing": "미제공", "invalid": "자료 이상", "zero": "분모 0", "excluded": "비교 대상 아님"}[reason]
	return lang.Text(lang.Current(), key)
}

func consoleRateText(rate store.CacheRate, digits int) string {
	if rate.Reason != "" {
		return "—"
	}
	return strconv.FormatFloat(rate.Ratio*100, 'f', digits, 64) + "%"
}

func consoleCallFields(row consoleRow, payload string) {
	var call consoleCall
	if json.Unmarshal([]byte(payload), &call) != nil {
		return
	}
	var args consoleToolArgs
	if json.Unmarshal(consoleArguments(call.Arguments), &args) != nil {
		return
	}
	switch call.Name {
	case "edit_file":
		row["path"], row["removed"], row["added"] = consoleEditCounts(args)
	case "write_file":
		row["path"], row["added"] = args.Path, consoleLines(args.Content)
	}
}

const consoleGoalUpdateLabel = "Goal 갱신"

// "<note key>/<field>", in the order a summary and the diff name them.
const consoleUpdateOrder = "goal/title goal/spec goal/summary goal/design task/title task/spec task/brief task/allowed task/touches"

func consoleFieldName(key, field string) string {
	return strings.ToUpper(key[:1]) + key[1:] + " " + field
}

func consoleFieldText(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var paths []string
	if json.Unmarshal(raw, &paths) == nil {
		return strings.Join(paths, "\n")
	}
	return string(raw)
}

type consoleGoalUpdate struct {
	By, Action string
	// A key is present only when that field changed; before is absent on notes recorded without it.
	Changed map[string]map[string]json.RawMessage `json:"changed"`
	Before  map[string]map[string]json.RawMessage `json:"before"`
}

func consoleGoalUpdateEvent(event store.Event) (consoleGoalUpdate, bool) {
	var note struct {
		Action consoleGoalUpdate `json:"operator_action"`
	}
	if event.Kind != "note" || json.Unmarshal([]byte(event.Payload), &note) != nil || note.Action.Action != "update_goal" {
		return consoleGoalUpdate{}, false
	}
	return note.Action, true
}

// Notes recorded without previous values name the new values instead.
func consoleGoalUpdateText(update consoleGoalUpdate) string {
	code := lang.Current()
	fields := update.Before
	if fields == nil {
		fields = update.Changed
	}
	var parts []string
	for _, entry := range strings.Fields(consoleUpdateOrder) {
		key, field, _ := strings.Cut(entry, "/")
		if fields[key][field] != nil {
			parts = append(parts, consoleFieldName(key, field))
		}
	}
	var deps []string
	_ = json.Unmarshal(update.Changed["task"]["deps"], &deps)
	for _, dep := range deps {
		parts = append(parts, lang.Text(code, "선행 +")+dep)
	}
	if update.By != "" {
		return consoleRoleName(code, update.By) + ": " + strings.Join(parts, " · ")
	}
	return strings.Join(parts, " · ")
}

func consoleEvent(event store.Event) consoleRow {
	var note struct {
		DesignStream json.RawMessage `json:"design_stream"`
	}
	if event.Kind == "note" && json.Unmarshal([]byte(event.Payload), &note) == nil && len(note.DesignStream) > 0 && string(note.DesignStream) != "null" {
		row := consoleRow{"seq": event.Seq, "at": event.At, "kind": event.Kind, "design_stream": true}
		var stream store.DesignStreamEvent
		if json.Unmarshal(note.DesignStream, &stream) == nil && stream.Kind == "commentary" {
			row["design_stream"] = "commentary"
			row["request"], row["attempt"], row["item"] = stream.Request, stream.Attempt, stream.Item
			row["op"], row["text"] = stream.Op, stream.Text
		}
		return row
	}
	return consoleLogEvent(event)
}

func consoleLogEvent(event store.Event) consoleRow {
	code := lang.Current()
	label, text := consoleEventSummary(event)
	row := consoleRow{"seq": event.Seq, "at": event.At, "kind": event.Kind}
	switch event.Kind {
	case "tool_call":
		label, text = consoleCallSummary(event.Payload)
		consoleCallFields(row, event.Payload)
	case "tool_result":
		var tone string
		label, text, tone = consoleResultSummary(event.Payload)
		row["result"], row["tone"] = consoleCut(text, 160), tone
	case "model_request":
		var request consoleRequest
		if json.Unmarshal([]byte(event.Payload), &request) == nil {
			label, text = "모델", fmt.Sprintf(lang.Text(code, "대화 %d개"), len(request.Items)+request.Keep+len(request.Append))
			row["model"] = request.Model
			if request.Refresh {
				row["refresh"], label, text = true, "캐시 갱신", lang.Text(code, "캐시 갱신")
			}
			if request.Effort != "" {
				row["effort"] = request.Effort
			}
		}
	case "model_response":
		text, label = consoleModelFields(row, event.Payload), "모델"
		if row["refresh"] == true {
			label = "캐시 갱신"
		}
	}
	if event.Kind == "tool_call" || event.Kind == "tool_result" {
		var call consoleCall
		_ = json.Unmarshal([]byte(event.Payload), &call)
		if call.CallID != "" {
			row["call"] = call.CallID
		}
	}
	row["more"] = consoleEventOpens(event.Kind, label, text)
	if label != "실패" {
		label = lang.Text(code, label)
	}
	row["label"], row["text"] = label, consoleCut(text, 160)
	return row
}

// A Goal update row opens even when its short field list already fits the summary.
func consoleEventOpens(kind, label, text string) bool {
	switch kind {
	case "tool_call", "tool_result", "model_request", "model_response":
		return true
	}
	return label == consoleGoalUpdateLabel || strings.HasSuffix(text, "…") || utf8.RuneCountInString(text) > 160
}
