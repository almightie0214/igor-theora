package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"strings"
)

func (c *GateCommand) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return fmt.Errorf("gate command must not be empty")
	}
	if trimmed[0] == '[' {
		var argv []string
		if err := json.Unmarshal(trimmed, &argv); err != nil {
			return err
		}
		*c = GateCommand{Argv: argv}
		return nil
	}
	if trimmed[0] != '{' {
		return fmt.Errorf("gate command must be an argv array or object")
	}
	var raw struct {
		Argv  []string   `json:"argv"`
		Paths []string   `json:"paths"`
		JUnit *GateJUnit `json:"junit"`
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&raw); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return fmt.Errorf("gate command must contain one JSON value")
	}
	if raw.Paths != nil && len(raw.Paths) == 0 {
		return fmt.Errorf("gate.commands paths must not be empty")
	}
	*c = GateCommand{Argv: raw.Argv, Paths: raw.Paths, JUnit: raw.JUnit}
	return nil
}

func (c GateCommand) MarshalJSON() ([]byte, error) {
	if len(c.Paths) == 0 && c.JUnit == nil {
		return json.Marshal(c.Argv)
	}
	type commandObject GateCommand
	return json.Marshal(commandObject(c))
}

func ParseGate(data []byte) (Gate, error) {
	if err := rejectNull(data); err != nil {
		return Gate{}, fmt.Errorf("decode gate: %w", err)
	}
	gate := Gate{}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&gate); err != nil {
		return Gate{}, fmt.Errorf("decode gate: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return Gate{}, fmt.Errorf("gate must contain exactly one JSON object")
	}
	if len(gate.Commands) == 0 {
		return Gate{}, fmt.Errorf("gate.commands must contain at least one command")
	}
	if err := validateCommands("gate.commands", gate.CommandArgvs()); err != nil {
		return Gate{}, err
	}
	if gate.Affected != nil {
		if err := validateCommands("gate.affected", [][]string{gate.Affected}); err != nil {
			return Gate{}, err
		}
	}
	for i, cmd := range gate.Commands {
		if err := validateGatePaths(i, cmd.Paths); err != nil {
			return Gate{}, err
		}
		if err := validateGateJUnit(i, cmd.JUnit); err != nil {
			return Gate{}, err
		}
		if cmd.UsesAffected() && len(gate.Affected) == 0 {
			return Gate{}, fmt.Errorf("gate.json: {affected} without affected")
		}
	}
	return gate, nil
}

func validateGateJUnit(index int, junit *GateJUnit) error {
	if junit == nil {
		return nil
	}
	if err := validateGateRelPath(junit.Path, false); err != nil {
		return fmt.Errorf("gate.commands[%d].junit.path: %w", index, err)
	}
	if junit.Root != "" {
		if err := validateGateRelPath(junit.Root, true); err != nil {
			return fmt.Errorf("gate.commands[%d].junit.root: %w", index, err)
		}
	}
	return nil
}

func validateGateRelPath(value string, allowDot bool) error {
	if strings.TrimSpace(value) == "" || strings.TrimSpace(value) != value {
		return fmt.Errorf("path %q must not be empty or padded", value)
	}
	if strings.HasPrefix(value, "/") || strings.HasSuffix(value, "/") || strings.ContainsAny(value, "\\:\x00") {
		return fmt.Errorf("path %q must be repository-relative with slash separators", value)
	}
	if allowDot && value == "." {
		return nil
	}
	for _, seg := range strings.Split(value, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return fmt.Errorf("invalid path segment in %q", value)
		}
	}
	return nil
}

func validateGatePaths(index int, patterns []string) error {
	for j, pattern := range patterns {
		if err := validateGatePathPattern(pattern); err != nil {
			return fmt.Errorf("gate.commands[%d].paths[%d]: %w", index, j, err)
		}
	}
	return nil
}

func validateGatePathPattern(pattern string) error {
	body := strings.TrimPrefix(pattern, "!")
	if strings.TrimSpace(body) == "" || strings.HasPrefix(body, "!") {
		return fmt.Errorf("empty or invalid negation pattern %q", pattern)
	}
	if strings.HasPrefix(body, "/") || strings.ContainsAny(body, "\\\x00") {
		return fmt.Errorf("pattern %q must be repository-relative with slash separators", pattern)
	}
	trimmed := strings.TrimSuffix(body, "/")
	if trimmed == "" {
		return fmt.Errorf("empty path pattern %q", pattern)
	}
	for _, seg := range strings.Split(trimmed, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return fmt.Errorf("invalid path segment in %q", pattern)
		}
		if _, err := path.Match(seg, ""); err != nil {
			return fmt.Errorf("invalid glob %q: %w", pattern, err)
		}
	}
	return nil
}
