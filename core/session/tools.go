package session

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"slices"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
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
	Edit(path, old, replacement string) error
}

var _ Executor = (*sandbox.Worker)(nil)

type tool struct {
	name, description  string
	required, optional []string
}

var (
	shell       = tool{"shell", "Run a " + sandbox.ShellName + " command. For continuing child output, run the program directly with background=true instead of using & and read it with shell_output.", []string{"command"}, []string{"dir", "env", "timeout_seconds", "background"}}
	shellOutput = tool{"shell_output", "Read new background output.", []string{"id"}, nil}
	shellStop   = tool{"shell_stop", "Stop a background command.", []string{"id"}, nil}
	readFile    = tool{"read", "Read text or view a PNG, JPEG, GIF or WebP image.", []string{"path"}, nil}
	writeFile   = tool{"write", "Write text to a file.", []string{"path", "content"}, nil}
	editFile    = tool{"edit", "Replace one occurrence of old with new.", []string{"path", "old", "new"}, nil}
	recall      = tool{"recall", "Retrieve a transcript item by id, search excerpts by word, or read a history section by its index entry number.", nil, []string{"id", "word", "section"}}
	report      = tool{"report", "Finish the session with a status and brief interpretation.", []string{"status", "summary"}, nil}
)

const maxTimeoutSeconds = math.MaxInt64 / int64(time.Second)

func toolSpecs(tools []tool) []codex.ToolSpec {
	var specs []codex.ToolSpec
	for _, t := range tools {
		properties := map[string]any{}
		for _, key := range slices.Concat(t.required, t.optional) {
			switch key {
			case "env":
				properties[key] = map[string]any{"type": "object", "additionalProperties": map[string]string{"type": "string"}}
			case "timeout_seconds":
				properties[key] = map[string]any{"type": "integer", "minimum": 0, "maximum": maxTimeoutSeconds}
			case "background":
				properties[key] = map[string]string{"type": "boolean"}
			case "id", "section":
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
	reportRows Report
	background bool
	id         uint64
	section    uint64
	text       map[string]string
	env        map[string]string
	timeout    time.Duration
}

func (t tool) parse(input string) (arguments, error) {
	a := arguments{text: map[string]string{}}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(input), &fields); err != nil {
		return a, err
	}
	for _, key := range t.required {
		if _, ok := fields[key]; !ok {
			return a, fmt.Errorf("missing argument %q", key)
		}
	}
	for key, value := range fields {
		if !slices.Contains(t.required, key) && !slices.Contains(t.optional, key) {
			return a, fmt.Errorf("unknown argument %q", key)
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
	case "background":
		return a.setBackground(value)
	case "id":
		if json.Unmarshal(value, &a.id) != nil || a.id == 0 {
			return errors.New("id must be a positive integer")
		}
	case "section":
		if json.Unmarshal(value, &a.section) != nil || a.section == 0 {
			return errors.New("section must be a positive integer")
		}
	case "env":
		return a.setEnv(value)
	case "timeout_seconds":
		return a.setTimeout(value)
	default:
		var text *string
		if err := json.Unmarshal(value, &text); err != nil || text == nil {
			return fmt.Errorf("%s must be a string", key)
		}
		a.text[key] = *text
	}
	return nil
}

func (a *arguments) setBackground(value json.RawMessage) error {
	var flag *bool
	if json.Unmarshal(value, &flag) != nil || flag == nil {
		return fmt.Errorf("background must be a boolean")
	}
	a.background = *flag
	return nil
}

func (a *arguments) setTimeout(value json.RawMessage) error {
	var seconds *int64
	if err := json.Unmarshal(value, &seconds); err != nil || seconds == nil || *seconds < 0 || *seconds > maxTimeoutSeconds {
		return fmt.Errorf("timeout_seconds must be an integer from 0 to %d", maxTimeoutSeconds)
	}
	a.timeout = time.Duration(*seconds) * time.Second
	return nil
}

func (s *conversation) builtinArgs(call codex.Item) (arguments, error) {
	index := slices.IndexFunc(s.builtins, func(t tool) bool { return t.name == call.Name })
	if index < 0 {
		return arguments{}, fmt.Errorf("unknown tool %q", call.Name)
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
		return ToolResult{Text: "error: " + err.Error()}, nil, nil
	}
	result := "ok"
	switch call.Name {
	case "read", "shell":
		// These are the only worker operations available to a reviewer.
		if err := s.ensureExecutor(); err != nil {
			return ToolResult{Text: "error: " + err.Error()}, nil, err
		}
		if call.Name == "shell" {
			return ToolResult{Text: s.shell(ctx, a)}, nil, nil
		}
		text, _ := s.read(a.text["path"])
		return ToolResult{Text: text}, nil, nil
	case "shell_output":
		return ToolResult{Text: s.shellOutput(a.id)}, nil, nil
	case "shell_stop":
		result, err = s.stopBackground(a.id)
		result = cmp.Or(result, "ok")
	case "recall":
		result, err = s.log.recall(a)
	case "write":
		err = s.executor.WriteFile(a.text["path"], []byte(a.text["content"]))
	case "edit":
		err = s.executor.Edit(a.text["path"], a.text["old"], a.text["new"])
	case "report":
		var report *Report
		report, err = a.report(s.Tools)
		if err == nil {
			return ToolResult{Text: "ok", End: Reported}, report, nil
		}
	}
	if err != nil {
		return ToolResult{Text: "error: " + err.Error()}, nil, nil
	}
	if call.Name == "write" || call.Name == "edit" {
		s.recordChange(a.text["path"])
	}
	return ToolResult{Text: result}, nil, nil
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
		status += " stopped=" + res.Stopped + " (" + sandbox.StopText(res.Stopped) + ")"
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

func (a *arguments) setEnv(value json.RawMessage) error {
	var env map[string]*string
	if err := json.Unmarshal(value, &env); err != nil || env == nil {
		return errors.New("env must be an object with string values")
	}
	a.env = make(map[string]string, len(env))
	for name, val := range env {
		if val == nil {
			return fmt.Errorf("env[%q] must be a string", name)
		}
		a.env[name] = *val
	}
	return nil
}
