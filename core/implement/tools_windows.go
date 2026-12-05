package implement

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

type Executor interface {
	Run(command, dir string, env map[string]string, timeout time.Duration) (sandbox.Result, error)
	ReadFile(path string) ([]byte, error)
	WriteFile(path string, data []byte) error
	Edit(path, old, replacement string) error
}

var _ Executor = (*sandbox.Worker)(nil)

type tool struct {
	name, description  string
	required, optional []string
}

var tools = []tool{
	{"shell", "Run a cmd.exe command in the sandbox. Zero timeout means no deadline.", []string{"command"}, []string{"dir", "env", "timeout_seconds"}},
	{"read", "Read a file as text.", []string{"path"}, nil},
	{"write", "Write text to a file.", []string{"path", "content"}, nil},
	{"edit", "Replace one occurrence of old with new.", []string{"path", "old", "new"}, nil},
	{"report", "Finish the session with a status and brief interpretation or question.", []string{"status", "summary"}, nil},
}

const maxTimeoutSeconds = math.MaxInt64 / int64(time.Second)

func toolSpecs() []codex.ToolSpec {
	var specs []codex.ToolSpec
	for _, t := range tools {
		properties := map[string]any{}
		for _, key := range slices.Concat(t.required, t.optional) {
			switch key {
			case "env":
				properties[key] = map[string]any{"type": "object", "additionalProperties": map[string]string{"type": "string"}}
			case "timeout_seconds":
				properties[key] = map[string]any{"type": "integer", "minimum": 0, "maximum": maxTimeoutSeconds}
			case "status":
				properties[key] = map[string]any{"type": "string", "enum": []string{"done", "blocked", "question"}}
			default:
				properties[key] = map[string]string{"type": "string"}
			}
		}
		schema, _ := json.Marshal(map[string]any{"type": "object", "properties": properties,
			"required": t.required, "additionalProperties": false})
		specs = append(specs, codex.ToolSpec{Name: t.name, Description: t.description, Parameters: schema})
	}
	return specs
}

type arguments struct {
	text    map[string]string
	env     map[string]string
	timeout time.Duration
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
	case "env":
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

func execute(e Executor, call codex.Item) (string, *Report) {
	index := slices.IndexFunc(tools, func(t tool) bool { return t.name == call.Name })
	if index < 0 {
		return fmt.Sprintf("error: unknown tool %q", call.Name), nil
	}
	a, err := tools[index].parse(call.Arguments)
	if err != nil {
		return "error: " + err.Error(), nil
	}
	switch call.Name {
	case "shell":
		res, runErr := e.Run(a.text["command"], a.text["dir"], a.env, a.timeout)
		output := fmt.Sprintf("exit_code=%d\nstdout:\n%s\nstderr:\n%s", res.ExitCode, excerpt(res.Stdout), excerpt(res.Stderr))
		if runErr != nil {
			output += "\nerror: " + runErr.Error()
		}
		return output, nil
	case "read":
		var data []byte
		data, err = e.ReadFile(a.text["path"])
		if err == nil {
			return string(data), nil
		}
	case "write":
		err = e.WriteFile(a.text["path"], []byte(a.text["content"]))
	case "edit":
		err = e.Edit(a.text["path"], a.text["old"], a.text["new"])
	case "report":
		status, summary := a.text["status"], a.text["summary"]
		if status != "done" && status != "blocked" && status != "question" {
			return "error: status must be done, blocked or question", nil
		}
		if strings.TrimSpace(summary) == "" {
			return "error: summary must contain a brief interpretation or question", nil
		}
		return "ok", &Report{Status: status, Summary: summary}
	}
	if err != nil {
		return "error: " + err.Error(), nil
	}
	return "ok", nil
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
