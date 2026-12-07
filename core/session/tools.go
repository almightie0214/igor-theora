package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

type Executor interface {
	Spawn([]string, map[string]string, string, func([]byte)) (io.ReadWriteCloser, string, error)
	FormatOutput([]byte) ([]byte, error)
	Background(sandbox.Command) (uint64, error)
	Output(uint64) (sandbox.Result, bool, error)
	Stop(uint64) error
	Run(context.Context, sandbox.Command) (sandbox.Result, error)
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
	shell       = tool{"shell", "Run a " + sandbox.ShellName + " command.", []string{"command"}, []string{"dir", "env", "timeout_seconds", "background"}}
	shellOutput = tool{"shell_output", "Read new background output.", []string{"id"}, nil}
	shellStop   = tool{"shell_stop", "Stop a background command.", []string{"id"}, nil}
	readFile    = tool{"read", "Read text or view a PNG, JPEG, GIF or WebP image.", []string{"path"}, nil}
	writeFile   = tool{"write", "Write text to a file.", []string{"path", "content"}, nil}
	editFile    = tool{"edit", "Replace one occurrence of old with new.", []string{"path", "old", "new"}, nil}
	recall      = tool{"recall", "Retrieve an original transcript item by id, or find ids and excerpts by word.", nil, []string{"id", "word"}}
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
			case "id":
				properties[key] = map[string]any{"type": "integer", "minimum": 1}
			case "status":
				properties[key] = map[string]any{"type": "string", "enum": []string{"done", "blocked"}}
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
	background bool
	id         uint64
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
	switch key {
	case "background":
		if string(value) == "null" || json.Unmarshal(value, &a.background) != nil {
			return errors.New("background must be a boolean")
		}
	case "id":
		if json.Unmarshal(value, &a.id) != nil || a.id == 0 {
			return errors.New("id must be a positive integer")
		}
	case "env":
		return a.setEnv(value)
	case "timeout_seconds":
		var seconds *int64
		if err := json.Unmarshal(value, &seconds); err != nil || seconds == nil || *seconds < 0 || *seconds > maxTimeoutSeconds {
			return fmt.Errorf("timeout_seconds must be an integer from 0 to %d", maxTimeoutSeconds)
		}
		a.timeout = time.Duration(*seconds) * time.Second
	default:
		var text *string
		if err := json.Unmarshal(value, &text); err != nil || text == nil {
			return fmt.Errorf("%s must be a string", key)
		}
		a.text[key] = *text
	}
	return nil
}

func (s *conversation) builtinArgs(call codex.Item) (arguments, error) {
	index := slices.IndexFunc(s.builtins, func(t tool) bool { return t.name == call.Name })
	if index < 0 {
		return arguments{}, fmt.Errorf("unknown tool %q", call.Name)
	}
	a, err := s.builtins[index].parse(call.Arguments)
	if err == nil && s.Role == "assistant" && a.text["path"] != "" {
		a.text["path"], err = expandUserPath(a.text["path"])
	}
	return a, err
}

func (s *conversation) builtin(ctx context.Context, call codex.Item) (string, *Report) {
	a, err := s.builtinArgs(call)
	if err != nil {
		return "error: " + err.Error(), nil
	}
	e := s.Tools.Executor
	switch call.Name {
	case "shell":
		return s.shell(ctx, a)
	case "shell_output":
		return s.shellOutput(a.id), nil
	case "shell_stop":
		err = s.stopBackground(a.id)
	case "recall":
		text, err := s.log.recall(a)
		if err != nil {
			return "error: " + err.Error(), nil
		}
		return text, nil
	case "read":
		return s.read(a.text["path"])
	case "write":
		err = e.WriteFile(a.text["path"], []byte(a.text["content"]))
	case "edit":
		err = e.Edit(a.text["path"], a.text["old"], a.text["new"])
	case "report":
		return a.report(s.Tools.Acceptance)
	}
	if err != nil {
		return "error: " + err.Error(), nil
	}
	if call.Name == "write" || call.Name == "edit" {
		s.work = &WorkFact{Action: "changed", Path: a.text["path"]}
	}
	return "ok", nil
}

func shellResult(res sandbox.Result, done bool, err error) string {
	status := "running"
	if done {
		status = fmt.Sprintf("exit_code=%d", res.Exit)
	}
	if res.Stopped != "" {
		status += " stopped=" + res.Stopped
	}
	out := fmt.Sprintf("%s\nstdout:\n%s\nstderr:\n%s", status, excerpt(res.Stdout), excerpt(res.Stderr))
	if err != nil {
		out += "\nerror: " + err.Error()
	}
	return out
}

func excerpt(data []byte) string {
	const edge = 4 << 10
	if len(data) <= 2*edge {
		return string(data)
	}
	head, tail := edge, len(data)-edge
	for head > 0 && !utf8.RuneStart(data[head]) {
		head--
	}
	for tail < len(data) && !utf8.RuneStart(data[tail]) {
		tail++
	}
	return fmt.Sprintf("%s\n[… truncated %d bytes …]\n%s", data[:head], tail-head, data[tail:])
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

func (a arguments) report(acceptance bool) (string, *Report) {
	status, summary := a.text["status"], a.text["summary"]
	if status != "done" && status != "blocked" {
		return "error: status must be done or blocked", nil
	}
	if strings.TrimSpace(summary) == "" {
		return "error: summary must contain a brief interpretation", nil
	}
	command := a.text["command"]
	if acceptance && status == "done" && strings.TrimSpace(command) == "" {
		return "error: command is required to finish an acceptance test piece", nil
	}
	return "ok", &Report{Status: status, Summary: summary, Command: command}
}
