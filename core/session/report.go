package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
)

type Finding struct {
	Number      int    `json:"number"`
	Location    string `json:"location"`
	Observation string `json:"observation"`
	Expected    string `json:"expected"`
	Reraises    int    `json:"reraises,omitzero"`
	FailureKey  string `json:"failure_key,omitempty"`
}

type Disposition struct {
	Number int    `json:"number"`
	Action string `json:"action"`
	Cause  string `json:"cause,omitempty"`
	Reason string `json:"reason"`
}

type CauseCheck struct {
	Number int    `json:"number"`
	Closed bool   `json:"closed"`
	Reason string `json:"reason"`
}

type AcceptanceIssue struct {
	Test   string `json:"test"`
	Reason string `json:"reason"`
}

func (i AcceptanceIssue) String() string {
	return "고정 인수 테스트 오류 (" + i.Test + "): " + i.Reason
}

type Report struct {
	Status, Summary, Command string
	Findings                 []Finding
	Dispositions             []Disposition
	Checks                   []CauseCheck
	AcceptanceWrong          *AcceptanceIssue
}

var reportSchemas = map[string]*jsonschema.Resolved{
	"findings":         reportSchema[Finding](true),
	"dispositions":     reportSchema[Disposition](true),
	"checks":           reportSchema[CauseCheck](true),
	"acceptance_wrong": reportSchema[AcceptanceIssue](false),
}

// Use the same schema for the provider's tool description and for validation.
// Presence matters even for closed=false, which is a valid cause check.
func reportSchema[T any](array bool) *jsonschema.Resolved {
	item, err := jsonschema.For[T](&jsonschema.ForOptions{TypeSchemas: map[reflect.Type]*jsonschema.Schema{
		reflect.TypeFor[int](): {Type: "integer", Minimum: new(1.0)},
	}})
	if err != nil {
		panic(err)
	}
	delete(item.Properties, "failure_key") // Only gate checks supply failure keys.
	if action := item.Properties["action"]; action != nil {
		action.Enum = []any{"fixed", "rejected"}
	}
	if array {
		item = &jsonschema.Schema{Type: "array", Items: item}
	}
	resolved, err := item.Resolve(nil)
	if err != nil {
		panic(err)
	}
	return resolved
}

func (r *Report) decodeField(key string, raw json.RawMessage) error {
	var rows any
	if err := json.Unmarshal(raw, &rows); err != nil {
		return err
	}
	if err := reportSchemas[key].Validate(rows); err != nil {
		return fmt.Errorf("%s: %w", key, err)
	}
	switch key {
	case "findings":
		return json.Unmarshal(raw, &r.Findings)
	case "dispositions":
		return json.Unmarshal(raw, &r.Dispositions)
	case "acceptance_wrong":
		return json.Unmarshal(raw, &r.AcceptanceWrong)
	default:
		return json.Unmarshal(raw, &r.Checks)
	}
}

func (a arguments) report(tools Tools) (*Report, error) {
	r := &a.reportFields
	if tools.CauseFindings != nil {
		return r, r.validateChecks(tools.CauseFindings)
	}
	if tools.Review {
		if issue := r.AcceptanceWrong; issue != nil && (strings.TrimSpace(issue.Test) == "" || strings.TrimSpace(issue.Reason) == "") {
			return nil, errors.New("acceptance_wrong requires nonempty test and reason")
		}
		return r, r.validateFindings(tools.Findings)
	}
	r.Status, r.Summary, r.Command = a.text["status"], a.text["summary"], a.text["command"]
	if r.Status != "done" && r.Status != "blocked" {
		return nil, errors.New("status must be done or blocked")
	}
	if strings.TrimSpace(r.Summary) == "" {
		return nil, errors.New("summary must contain a brief interpretation")
	}
	if tools.Acceptance && r.Status == "done" && strings.TrimSpace(r.Command) == "" {
		return nil, errors.New("command is required to finish an acceptance test piece")
	}
	return r, r.validateDispositions(tools.Findings)
}

func findingNumbers(findings []Finding) map[int]bool {
	numbers := make(map[int]bool, len(findings))
	for _, f := range findings {
		numbers[f.Number] = true
	}
	return numbers
}

func (r *Report) validateFindings(previous []Finding) error {
	prior := findingNumbers(previous)
	seen := make(map[int]bool)
	for _, f := range r.Findings {
		if seen[f.Number] {
			return fmt.Errorf("duplicate finding number %d", f.Number)
		}
		seen[f.Number] = true
		if f.Reraises != 0 && !prior[f.Reraises] {
			return fmt.Errorf("reraises %d is not a previous finding", f.Reraises)
		}
		if strings.TrimSpace(f.Location) == "" || strings.TrimSpace(f.Observation) == "" || strings.TrimSpace(f.Expected) == "" {
			return fmt.Errorf("finding %d requires nonempty location, observation and expected", f.Number)
		}
	}
	return nil
}

func (r *Report) validateDispositions(findings []Finding) error {
	remaining := findingNumbers(findings)
	for _, d := range r.Dispositions {
		if !remaining[d.Number] {
			return fmt.Errorf("unknown or duplicate disposition number %d", d.Number)
		}
		delete(remaining, d.Number)
		if strings.TrimSpace(d.Reason) == "" {
			return fmt.Errorf("disposition %d requires a reason", d.Number)
		}
		if d.Action == "fixed" && strings.TrimSpace(d.Cause) == "" {
			return fmt.Errorf("fixed disposition %d requires a cause", d.Number)
		}
	}
	if len(remaining) > 0 {
		return errors.New("dispositions must cover every assigned finding exactly once")
	}
	return nil
}

func (r *Report) validateChecks(findings []Finding) error {
	remaining := findingNumbers(findings)
	for _, c := range r.Checks {
		if !remaining[c.Number] {
			return fmt.Errorf("unknown or duplicate cause check number %d", c.Number)
		}
		delete(remaining, c.Number)
		if strings.TrimSpace(c.Reason) == "" {
			return fmt.Errorf("cause check %d requires a reason", c.Number)
		}
	}
	if len(remaining) > 0 {
		return errors.New("checks must cover every fixed finding exactly once")
	}
	return nil
}
