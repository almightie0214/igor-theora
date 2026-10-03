package flow

import (
	"fmt"
	"strings"
)

type ValidationCode string

const (
	InvalidScope        ValidationCode = "invalid_scope"
	InvalidDefinition   ValidationCode = "invalid_definition"
	DuplicateDefinition ValidationCode = "duplicate_definition"
	DanglingReference   ValidationCode = "dangling_reference"
	CycleDetected       ValidationCode = "cycle"
	InvalidEdge         ValidationCode = "invalid_edge"
	InvalidOutcome      ValidationCode = "invalid_outcome"
	InvalidPort         ValidationCode = "invalid_port"
	InvalidCompletion   ValidationCode = "invalid_completion"
	InvalidPolicy       ValidationCode = "invalid_policy"
)

type ValidationError struct {
	Code   ValidationCode
	Path   string
	Detail string
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("%s at %s: %s", e.Code, e.Path, e.Detail)
}
func invalid(code ValidationCode, path, detail string) error {
	return &ValidationError{code, path, detail}
}
func blank[S ~string](s S) bool { return strings.TrimSpace(string(s)) == "" }

// ValidateBundle performs no IO and does not mutate the borrowed candidate.
// Diagnostics follow payload order, never map iteration order.
func ValidateBundle(project ProjectKey, b GoalBundle) error {
	if blank(project) || project != b.Project {
		return invalid(InvalidScope, "project", "project namespace mismatch or empty")
	}
	if blank(b.ID) || blank(b.Key) || blank(b.Objective) || len(b.Tasks) == 0 {
		return invalid(InvalidDefinition, "goal", "identity, key, objective and tasks are required")
	}
	if err := validateAuthoringOrigin(b.AuthoringOrigin); err != nil {
		return err
	}
	if err := validateRevision(b.Graph, "goal.graph"); err != nil {
		return err
	}
	tasks := make(map[TaskID]bool)
	keys := make(map[TaskKey]bool)
	graphs := map[GraphID]bool{b.Graph.ID: true}
	nodes := make(map[WorkID]bool)
	for i, t := range b.Tasks {
		path := fmt.Sprintf("tasks[%d]", i)
		if err := validateTaskIdentity(t, path, tasks, keys, graphs); err != nil {
			return err
		}
		if err := validateExecution(t.Workflow, path+".graph", nodes); err != nil {
			return err
		}
	}
	return validateTaskEdges(b.Edges, tasks)
}

func validateAuthoringOrigin(source *AuthoringOrigin) error {
	if source != nil && (blank(source.Case) || source.Revision == 0 || source.Digest == ([32]byte{}) || blank(source.Decision)) {
		return invalid(InvalidDefinition, "goal.authoring_origin", "complete original approval reference required")
	}
	return nil
}

func validateRevision(r GraphRevision, path string) error {
	if blank(r.ID) || r.Revision == 0 {
		return invalid(InvalidDefinition, path, "graph identity and positive revision required")
	}
	return nil
}

func validateTaskIdentity(t Task, path string, ids map[TaskID]bool, keys map[TaskKey]bool, graphs map[GraphID]bool) error {
	if blank(t.ID) || blank(t.Key) || blank(t.Objective) {
		return invalid(InvalidDefinition, path, "task identity, key and objective required")
	}
	if ids[t.ID] || keys[t.Key] {
		return invalid(DuplicateDefinition, path, "duplicate task identity/key")
	}
	ids[t.ID] = true
	keys[t.Key] = true
	return nil
}

func validateNode(n WorkUnit, path string) error {
	if blank(n.ID) || blank(n.Key) || blank(n.ExecutorKey) {
		return invalid(InvalidDefinition, path, "node identity, key and executor required")
	}
	if err := validatePolicy(n.Policy, path+".policy"); err != nil {
		return err
	}
	if len(n.Outcomes) == 0 {
		return invalid(InvalidOutcome, path, "outcomes required")
	}
	seen := make(map[string]bool)
	for _, outcome := range n.Outcomes {
		if blank(outcome) || seen[outcome] {
			return invalid(InvalidOutcome, path, "empty or duplicate outcome")
		}
		seen[outcome] = true
	}
	if err := validatePorts(n.Inputs, path+".inputs"); err != nil {
		return err
	}
	return validatePorts(n.Outputs, path+".outputs")
}

func validatePolicy(p *RetryPolicy, path string) error {
	if p == nil {
		return invalid(InvalidPolicy, path, "explicit policy required")
	}
	if p.Revision == 0 || p.MaxRetries < 0 || p.RetryDelay < 0 {
		return invalid(InvalidPolicy, path, "invalid revision, retry count or delay")
	}
	if p.OnExhausted != ExhaustedPark && p.OnExhausted != ExhaustedFail {
		return invalid(InvalidPolicy, path, "exhaustion must park or fail")
	}
	return nil
}

func validatePorts(ports []Port, path string) error {
	seen := make(map[string]bool)
	for _, p := range ports {
		if blank(p.Name) || blank(p.Type) || seen[p.Name] {
			return invalid(InvalidPort, path, "invalid or duplicate port contract")
		}
		seen[p.Name] = true
	}
	return nil
}
