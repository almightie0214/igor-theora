package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"
)

type GateSources struct {
	Roots   []string `json:"roots,omitempty"`
	Exclude []string `json:"exclude,omitempty"`
}

type GatePrepare struct {
	Argv    []string `json:"argv"`
	Keys    []string `json:"keys"`
	Outputs []string `json:"outputs"`
}

type GateTest struct {
	Runner  string   `json:"runner"`
	Dir     string   `json:"dir,omitempty"`
	Args    []string `json:"args,omitempty"`
	Include []string `json:"include,omitempty"`
	Exclude []string `json:"exclude,omitempty"`
	Config  []string `json:"config,omitempty"`
}

func (g Gate) Equal(other Gate) bool {
	return gateSourcesEqual(g.Sources, other.Sources) &&
		slices.EqualFunc(g.Prepare, other.Prepare, gatePrepareEqual) &&
		slices.EqualFunc(g.Tests, other.Tests, gateTestEqual) &&
		slices.Equal(g.Affected, other.Affected) &&
		slices.EqualFunc(g.Commands, other.Commands, GateCommand.Equal)
}

func gateSourcesEqual(a, b *GateSources) bool {
	if a == nil || b == nil {
		return a == b
	}
	return slices.Equal(a.Roots, b.Roots) && slices.Equal(a.Exclude, b.Exclude)
}

func gatePrepareEqual(a, b GatePrepare) bool {
	return slices.Equal(a.Argv, b.Argv) && slices.Equal(a.Keys, b.Keys) && slices.Equal(a.Outputs, b.Outputs)
}

func gateTestEqual(a, b GateTest) bool {
	return a.Runner == b.Runner &&
		a.Dir == b.Dir &&
		slices.Equal(a.Args, b.Args) &&
		slices.Equal(a.Include, b.Include) &&
		slices.Equal(a.Exclude, b.Exclude) &&
		slices.Equal(a.Config, b.Config)
}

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
		Argv       []string   `json:"argv"`
		Paths      []string   `json:"paths"`
		JUnit      *GateJUnit `json:"junit"`
		AfterTests bool       `json:"after_tests"`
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
	*c = GateCommand{Argv: raw.Argv, Paths: raw.Paths, JUnit: raw.JUnit, AfterTests: raw.AfterTests}
	return nil
}

func (c GateCommand) MarshalJSON() ([]byte, error) {
	if len(c.Paths) == 0 && c.JUnit == nil && !c.AfterTests {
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
	if len(gate.Tests) == 0 && len(gate.Commands) == 0 {
		return Gate{}, fmt.Errorf("gate.commands must contain at least one command")
	}
	if len(gate.Commands) == 0 {
		gate.Commands = nil
	}
	if err := validateGateSources(gate.Sources); err != nil {
		return Gate{}, err
	}
	if err := validateGatePrepare(gate.Prepare); err != nil {
		return Gate{}, err
	}
	if err := validateGateTests(gate.Tests); err != nil {
		return Gate{}, err
	}
	if err := validateGateCommands(gate); err != nil {
		return Gate{}, err
	}
	return gate, nil
}

func validateGateCommands(gate Gate) error {
	if err := validateCommands("gate.commands", gate.CommandArgvs()); err != nil {
		return err
	}
	if gate.Affected != nil {
		if err := validateCommands("gate.affected", [][]string{gate.Affected}); err != nil {
			return err
		}
	}
	for i, cmd := range gate.Commands {
		if err := validateGatePaths(i, cmd.Paths); err != nil {
			return err
		}
		if err := validateGateJUnit(i, cmd.JUnit); err != nil {
			return err
		}
		if cmd.UsesAffected() && len(gate.Affected) == 0 {
			return fmt.Errorf("gate.json: {affected} without affected")
		}
	}
	return nil
}

func validateGateSources(sources *GateSources) error {
	if sources == nil {
		return nil
	}
	if sources.Roots != nil && len(sources.Roots) == 0 {
		return fmt.Errorf("gate.sources.roots must not be empty")
	}
	if sources.Exclude != nil && len(sources.Exclude) == 0 {
		return fmt.Errorf("gate.sources.exclude must not be empty")
	}
	if len(sources.Roots) == 0 && len(sources.Exclude) == 0 {
		return fmt.Errorf("gate.sources must specify roots or exclude")
	}
	for i, root := range sources.Roots {
		if err := validateGateRelPath(root, true); err != nil {
			return fmt.Errorf("gate.sources.roots[%d]: %w", i, err)
		}
	}
	return validateGatePositivePatterns("gate.sources.exclude", sources.Exclude)
}

func validateGatePrepare(prepare []GatePrepare) error {
	if prepare != nil && len(prepare) == 0 {
		return fmt.Errorf("gate.prepare must not be empty")
	}
	argvs := make([][]string, len(prepare))
	for i, p := range prepare {
		argvs[i] = p.Argv
	}
	if err := validateCommands("gate.prepare", argvs); err != nil {
		return err
	}
	var outputs []string
	for i, p := range prepare {
		if err := validateGatePrepareEntry(i, p, &outputs); err != nil {
			return err
		}
	}
	return nil
}

func validateGatePrepareEntry(index int, p GatePrepare, outputs *[]string) error {
	if slices.Contains(p.Argv, "{affected}") || slices.Contains(p.Argv, "{changed-file}") {
		return fmt.Errorf("gate.prepare[%d].argv must not contain gate placeholders", index)
	}
	if len(p.Keys) == 0 {
		return fmt.Errorf("gate.prepare[%d].keys must not be empty", index)
	}
	for j, key := range p.Keys {
		if err := validateGatePreparePath(key); err != nil {
			return fmt.Errorf("gate.prepare[%d].keys[%d]: %w", index, j, err)
		}
	}
	if len(p.Outputs) == 0 {
		return fmt.Errorf("gate.prepare[%d].outputs must not be empty", index)
	}
	for j, out := range p.Outputs {
		if err := validateGatePreparePath(out); err != nil {
			return fmt.Errorf("gate.prepare[%d].outputs[%d]: %w", index, j, err)
		}
		for _, prev := range *outputs {
			if gatePathsOverlap(prev, out) {
				return fmt.Errorf("gate.prepare[%d].outputs[%d] %q overlaps with %q", index, j, out, prev)
			}
		}
		*outputs = append(*outputs, out)
	}
	return nil
}

func validateGatePreparePath(value string) error {
	if err := validateGateRelPath(value, false); err != nil {
		return err
	}
	if hasReservedGateSegment(value) {
		return fmt.Errorf("path %q must not reference .git or .theora", value)
	}
	return nil
}

func hasReservedGateSegment(value string) bool {
	for _, seg := range strings.Split(value, "/") {
		if strings.EqualFold(seg, ".git") || strings.EqualFold(seg, ".theora") {
			return true
		}
	}
	return false
}

func gatePathsOverlap(a, b string) bool {
	return a == b || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/")
}

func validateGateTests(tests []GateTest) error {
	if tests != nil && len(tests) == 0 {
		return fmt.Errorf("gate.tests must not be empty")
	}
	for i, test := range tests {
		if err := validateGateTestEntry(i, test); err != nil {
			return err
		}
	}
	return nil
}

func validateGateTestEntry(index int, test GateTest) error {
	switch test.Runner {
	case "go", "vitest", "node-test", "pytest":
	default:
		return fmt.Errorf("gate.tests[%d].runner %q must be go, vitest, node-test, or pytest", index, test.Runner)
	}
	if test.Dir != "" {
		if err := validateGateRelPath(test.Dir, true); err != nil {
			return fmt.Errorf("gate.tests[%d].dir: %w", index, err)
		}
	}
	if err := validateGateTestArgs(index, test.Args); err != nil {
		return err
	}
	for _, field := range []struct {
		name     string
		patterns []string
	}{
		{"include", test.Include},
		{"exclude", test.Exclude},
		{"config", test.Config},
	} {
		if field.patterns != nil && len(field.patterns) == 0 {
			return fmt.Errorf("gate.tests[%d].%s must not be empty", index, field.name)
		}
		if err := validateGatePositivePatterns(fmt.Sprintf("gate.tests[%d].%s", index, field.name), field.patterns); err != nil {
			return err
		}
	}
	return nil
}

func validateGateTestArgs(index int, args []string) error {
	if args != nil && len(args) == 0 {
		return fmt.Errorf("gate.tests[%d].args must not be empty", index)
	}
	for _, arg := range args {
		if strings.ContainsRune(arg, 0) {
			return fmt.Errorf("gate.tests[%d].args must not contain NUL", index)
		}
	}
	return nil
}

func validateGatePositivePatterns(field string, patterns []string) error {
	for i, pattern := range patterns {
		if err := validateGatePositivePattern(pattern); err != nil {
			return fmt.Errorf("%s[%d]: %w", field, i, err)
		}
	}
	return nil
}

func validateGatePositivePattern(pattern string) error {
	if strings.TrimSpace(pattern) == "" || strings.TrimSpace(pattern) != pattern {
		return fmt.Errorf("pattern %q must not be empty or padded", pattern)
	}
	if strings.HasPrefix(pattern, "!") {
		return fmt.Errorf("negation pattern %q is not allowed", pattern)
	}
	if strings.ContainsRune(pattern, ':') {
		return fmt.Errorf("pattern %q must be repository-relative with slash separators", pattern)
	}
	return validateGatePathPattern(pattern)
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
