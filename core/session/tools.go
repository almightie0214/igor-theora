package session

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

type Executor interface {
	StartBackground(sandbox.Command, func(uint64)) (uint64, string, error)
	Spawn([]string, map[string]string, string, func([]byte)) (io.ReadWriteCloser, string, error)
	FormatOutput([]byte) ([]byte, error)
	Output(uint64) (sandbox.Result, bool, error)
	Stop(uint64) error
	Run(context.Context, sandbox.Command) (sandbox.Result, bool, error)
	Status(uint64) (sandbox.Result, bool, error)
	ReadFile(path string, limit int64) ([]byte, error)
	WriteFile(path string, data []byte) error
	Search(path, pattern, glob string, around int) (*sandbox.SearchResult, error)
	ReadLines(path string, first, last int) (string, bool, error)
	ReadPages(path string, first, last int, limit int64) (sandbox.PDFPages, error)
	EditMany(path string, edits []sandbox.Edit) error
}

var _ Executor = (*sandbox.Worker)(nil)

type tool struct {
	name, description  string
	required, optional []string
}

func shell() tool {
	return tool{"shell", lang.Say("Run a %s command. Pass multi-line scripts or input via stdin (e.g. command \"python -\" with stdin). Use read, search, and edit for files, not shell cat/sed/grep or Python rewrites. Prefer foreground execution for tests and commands. Set timeout_seconds for short diagnostic commands. Run long independent commands with background=true only when you have parallel work; completed jobs arrive on the next request.", sandbox.ShellName), []string{"command"}, []string{"dir", "env", "timeout_seconds", "background", "stdin"}}
}

func shellOutput() tool {
	return tool{"shell_output", lang.Say("Wait up to 30 seconds for a complete output line or exit, accumulating partial progress output within a bounded byte budget. Server readiness lines return promptly. Do not poll repeatedly in a tight loop; prefer foreground shell unless doing independent parallel work."), []string{"id"}, nil}
}

func shellStop() tool {
	return tool{"shell_stop", lang.Say("Stop a background command."), []string{"id"}, nil}
}

func writeFile() tool {
	return tool{"write", lang.Say("Write text to a file, creating missing parent directories."), []string{"path", "content"}, nil}
}

func recall() tool {
	return tool{"recall", lang.Say("Use only for earlier items removed by compaction or shortened with [... recall(id=...) ...]. Retrieve an item by id, search transcript excerpts by word, or read an indexed history section by number. Do not use for workspace files or visible conversation items."), nil, []string{"id", "word", "section"}}
}

func report() tool {
	return tool{"report", lang.Say("Finish the session with a status and brief interpretation."), []string{"status", "summary"}, nil}
}

const maxTimeoutSeconds = math.MaxInt64 / int64(time.Second)

func toolSpecs(tools []tool) []codex.ToolSpec {
	var specs []codex.ToolSpec
	for _, t := range tools {
		properties := map[string]any{}
		for _, key := range slices.Concat(t.required, t.optional) {
			switch key {
			case "env":
				properties[key] = map[string]any{"type": "object", "additionalProperties": map[string]string{"type": "string"}}
			case "context_lines":
				properties[key] = map[string]any{"type": "integer", "minimum": 0, "maximum": 20}
			case "timeout_seconds":
				properties[key] = map[string]any{"type": "integer", "minimum": 0, "maximum": maxTimeoutSeconds}
			case "background", "verify", "writes":
				properties[key] = map[string]string{"type": "boolean"}
			case "edits":
				properties[key] = editSchema.Schema()
			case "patch":
				properties[key] = patchSchema.Schema()
			case "id", "section", "start_line", "end_line", "start_page", "end_page", "read_id":
				properties[key] = map[string]any{"type": "integer", "minimum": 1}
			case "status":
				properties[key] = map[string]any{"type": "string", "enum": []string{"done", "blocked"}}
			case "findings", "dispositions", "checks":
				properties[key] = reportSchemas[key].Schema()
			default:
				properties[key] = map[string]string{"type": "string"}
			}
		}
		schema, _ := json.Marshal(map[string]any{"type": "object", "properties": properties,
			"required": append([]string{}, t.required...), "additionalProperties": false})
		specs = append(specs, codex.ToolSpec{Name: t.name, Description: t.description, Parameters: schema})
	}
	return specs
}

type arguments struct {
	around      int
	reportRows  Report
	background  bool
	verify      bool
	first, last int
	firstPage   int
	lastPage    int
	edits       []sandbox.Replacement
	readID      int
	patch       []lineChange
	id          uint64
	section     uint64
	text        map[string]string
	env         map[string]string
	timeout     time.Duration
	timeoutSet  bool
}

func (t tool) parse(input string) (arguments, error) {
	a := arguments{text: map[string]string{}}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(input), &fields); err != nil {
		return a, err
	}
	for _, key := range t.required {
		if _, ok := fields[key]; !ok {
			return a, lang.Errorf("missing argument %q", key)
		}
	}
	for key, value := range fields {
		if !slices.Contains(t.required, key) && !slices.Contains(t.optional, key) {
			return a, lang.Errorf("unknown argument %q", key)
		}
		if err := a.set(key, value); err != nil {
			return a, err
		}
	}
	return a, nil
}

func (a *arguments) set(key string, value json.RawMessage) error {
	if reportSchemas[key] != nil {
		return a.reportRows.decodeRows(key, value)
	}
	switch key {
	case "background", "verify", "writes":
		return a.setFlag(key, value)
	case "context_lines":
		return a.setContextLines(value)
	case "start_line", "end_line", "start_page", "end_page", "edits", "read_id", "patch":
		return a.sourceOption(key, value)
	case "id", "section":
		return a.setIndex(key, value)
	case "env":
		return a.setEnv(value)
	case "timeout_seconds":
		return a.setTimeout(value)
	default:
		var text *string
		if err := json.Unmarshal(value, &text); err != nil || text == nil {
			return lang.Errorf("%s must be a string", key)
		}
		a.text[key] = *text
	}
	return nil
}

func (a *arguments) setFlag(key string, value json.RawMessage) error {
	var flag *bool
	if json.Unmarshal(value, &flag) != nil || flag == nil {
		return lang.Errorf("%s must be a boolean", key)
	}
	switch key { // The permission check reads writes.
	case "background":
		a.background = *flag
	case "verify":
		a.verify = *flag
	}
	return nil
}

func (a *arguments) setTimeout(value json.RawMessage) error {
	var seconds *int64
	if err := json.Unmarshal(value, &seconds); err != nil || seconds == nil || *seconds < 0 || *seconds > maxTimeoutSeconds {
		return lang.Errorf("timeout_seconds must be an integer from 0 to %d", maxTimeoutSeconds)
	}
	a.timeout = time.Duration(*seconds) * time.Second
	a.timeoutSet = true
	return nil
}

func (s *conversation) builtinArgs(call codex.Item) (arguments, error) {
	index := slices.IndexFunc(s.builtins, func(t tool) bool { return t.name == call.Name })
	if index < 0 {
		return arguments{}, lang.Errorf("unknown tool %q", call.Name)
	}
	a, err := s.builtins[index].parse(call.Arguments)
	if err == nil && s.Role == "assistant" && a.text["path"] != "" {
		a.text["path"] = expandUserPath(s.Profile, a.text["path"])
	}
	return a, err
}

func (s *conversation) executeBuiltin(ctx context.Context, call codex.Item) (ToolResult, *Report, error) {
	a, err := s.builtinArgs(call)
	if err != nil {
		return ToolResult{Failed: true, Text: "error: " + err.Error()}, nil, nil
	}
	result := "ok"
	switch call.Name {
	case "shell_output":
		return s.shellOutput(ctx, a.id), nil, nil
	case "shell_stop":
		result, err = s.stopBackground(a.id)
		result = cmp.Or(result, "ok")
	case "recall":
		result, err = s.recall(a)
	case "report":
		var report *Report
		report, err = a.report(s.Tools)
		if err == nil {
			return ToolResult{Text: "ok", End: Reported}, report, nil
		}
	default:
		e, openErr := s.Tools.OpenExecutor()
		if openErr != nil {
			return ToolResult{Failed: true, Text: "error: " + openErr.Error()}, nil, openErr
		}
		compare := s.watchChange(call.Name, a.text["path"])
		result, err = s.workerTool(ctx, e, call.Name, a)
		if err == nil {
			s.change = compare(ctx)
		}
	}
	if err != nil {
		return ToolResult{Failed: true, Text: "error: " + err.Error()}, nil, nil
	}
	if call.Name == "write" || call.Name == "edit" {
		s.recordChange(a.text["path"])
	}
	return ToolResult{Text: result, Failed: s.work != nil && s.work.Exit == nil && s.work.Error != ""}, nil, nil
}

func (s *conversation) recordChange(path string) {
	if s.WorkDir != "" && filepath.IsAbs(path) {
		if relative, err := filepath.Rel(s.WorkDir, path); err == nil && filepath.IsLocal(relative) {
			path = relative
		}
	}
	s.work = &WorkFact{Action: "changed", Path: path}
}

func shellResult(res sandbox.Result, done bool, err error) string {
	if !done && err != nil {
		// The command never ran, or its end was lost: there is no exit code or output.
		out := "error: " + err.Error()
		if res.Note != "" {
			out += "\n" + res.Note
		}
		return out
	}
	status := "running"
	if done {
		status = fmt.Sprintf("exit_code=%d", res.Exit)
	}
	if res.Stopped != "" {
		status += " stopped=" + res.Stopped + " (" + sandbox.StopText(res.Stopped).Error() + ")"
	}
	out := fmt.Sprintf("%s\nstdout:\n%s\nstderr:\n%s", status, res.Stdout, res.Stderr)
	if res.Note != "" {
		out = res.Note + "\n" + out
	}
	if err != nil {
		out += "\nerror: " + err.Error()
	}
	return out
}

// commandFrame matches the line shellResult puts ahead of a command's output, with why it was stopped.
var commandFrame = regexp.MustCompile(`(?:^|\n)(?:exit_code=-?\d+|running)(?: stopped=\w+ \(([^\n]*)\))?\nstdout:\n`)

// PlainOutput takes the marks for the model off an output: the frame shellResult writes and the source reference.
func PlainOutput(text string, work *WorkFact) string {
	if work == nil {
		return text
	}
	if work.Action != "shell" {
		return strings.TrimSuffix(text, work.readReference())
	}
	at := commandFrame.FindStringSubmatchIndex(text)
	if at == nil {
		return text
	}
	stdout, stderr, _ := strings.Cut(text[at[1]:], "\nstderr:\n")
	parts := []string{text[:at[0]], stdout, stderr}
	if at[2] >= 0 {
		parts = append(parts, text[at[2]:at[3]])
	}
	parts = slices.DeleteFunc(parts, func(s string) bool { return s == "" })
	for i := range parts {
		parts[i] = strings.TrimSuffix(parts[i], "\n")
	}
	return strings.Join(parts, "\n")
}

func (a *arguments) setEnv(value json.RawMessage) error {
	var env map[string]*string
	if err := json.Unmarshal(value, &env); err != nil || env == nil {
		return lang.Errorf("env must be an object with string values")
	}
	a.env = make(map[string]string, len(env))
	for name, val := range env {
		if val == nil {
			return lang.Errorf("env[%q] must be a string", name)
		}
		a.env[name] = *val
	}
	return nil
}

func (a *arguments) setIndex(key string, value json.RawMessage) error {
	dst := &a.id
	if key == "section" {
		dst = &a.section
	}
	if json.Unmarshal(value, dst) != nil || *dst == 0 {
		return lang.Errorf("%s must be a positive integer", key)
	}
	return nil
}

func (a *arguments) setContextLines(value json.RawMessage) error {
	var n *int
	if json.Unmarshal(value, &n) != nil || n == nil || *n < 0 || *n > 20 {
		return lang.Errorf("context_lines must be an integer from 0 to 20")
	}
	a.around = *n
	return nil
}
