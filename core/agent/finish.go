package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
)

func (l *loop) finishSubmit(call codex.Item) (bool, string, error) {
	var value Submit
	err := decodeArguments(call.Arguments, &value)
	if err == nil {
		err = validateSubmit(value, l.spec.RoundMessage, l.spec.Lane)
	}
	if err == nil && l.spec.CheckSubmit != nil {
		err = l.spec.CheckSubmit()
	}
	var notice string
	if err == nil && l.spec.Role == "implementer" && l.spec.CheckAdjacent != nil {
		notice, err = l.spec.CheckAdjacent(value)
	}
	if err != nil {
		return false, "submit rejected: " + err.Error(), nil
	}
	if notice != "" {
		l.pauseCalls = true
		return false, notice, nil
	}
	l.result.Kind, l.result.Submit = "submit", &value
	return true, "submitted", nil
}

func (l *loop) terminal(call codex.Item) (bool, string, error) {
	switch {
	case call.Name == "submit" && writerRole(l.spec.Role):
		return l.finishSubmit(call)
	case call.Name == "submit_review" && l.spec.Role == "reviewer":
		var value Review
		err := decodeArguments(call.Arguments, &value)
		if err == nil {
			err = validateReview(value, l.spec.PriorFindings, l.spec.PriorFix)
		}
		if err != nil {
			return false, "submit_review rejected: " + err.Error(), nil
		}
		l.result.Kind, l.result.Review = "submit_review", &value
		return true, "review submitted", nil
	case call.Name == "ask_user" && writerRole(l.spec.Role):
		if l.spec.Lane {
			l.denials++
			return false, "tool_denied: lanes cannot ask_user; report to the parent with submit", nil
		}
		var value Question
		err := decodeArguments(call.Arguments, &value)
		if err == nil && (strings.TrimSpace(value.Question) == "" || utf8.RuneCountInString(value.Question) > 2000) {
			err = errors.New("question must contain 1-2000 characters")
		}
		if err != nil {
			return false, "ask_user rejected: " + err.Error(), nil
		}
		l.result.Kind, l.result.Question = "ask_user", &value
		return true, "operator answer required", &RunError{Failure: "needs_input"}
	default:
		return false, "", nil
	}
}

func decodeArguments(raw string, target any) error {
	if strings.TrimSpace(raw) == "null" {
		return errors.New("arguments must be a JSON object")
	}
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(target); err != nil {
		return fmt.Errorf("invalid arguments: %w", err)
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return errors.New("arguments must contain one JSON object")
	}
	return nil
}

func validateSubmit(s Submit, round string, lane bool) error {
	first, _, _ := strings.Cut(s.Summary, "\n")
	if strings.TrimSpace(first) == "" || utf8.RuneCountInString(first) > 72 {
		return errors.New("summary first line must contain 1-72 characters")
	}
	if s.TestsRun == nil {
		return errors.New("tests_run must be an array")
	}
	if lane {
		if utf8.RuneCountInString(s.Summary) > 2000 {
			return errors.New("lane summary must contain at most 2000 characters")
		}
		return validateDispositions(s.Dispositions, nil)
	}
	if err := validateAdjacent(s.Adjacent); err != nil {
		return err
	}
	return validateDispositions(s.Dispositions, roundFindings(round))
}

func validateDispositions(dispositions []Disposition, indices []int) error {
	if len(indices) == 0 {
		if len(dispositions) != 0 {
			return errors.New(`this round has no "# Findings" section; submit dispositions as []`)
		}
		return nil
	}
	seen := make(map[int]bool)
	for _, d := range dispositions {
		if d.Finding < 1 || seen[d.Finding] {
			return errors.New("dispositions require unique positive finding indices")
		}
		if d.Action != "fixed" && d.Action != "rejected" {
			return errors.New("disposition action must be fixed or rejected")
		}
		if strings.TrimSpace(d.Reason) == "" {
			return errors.New("disposition reason is required")
		}
		if d.Action == "fixed" && strings.TrimSpace(d.Cause) == "" {
			return errors.New("fixed disposition requires cause: the broken rule or assumption, where it lives, and whether the same cause exists elsewhere")
		}
		seen[d.Finding] = true
	}
	if len(indices) != len(seen) {
		return errors.New("dispositions must cover every finding exactly once")
	}
	for _, index := range indices {
		if !seen[index] {
			return errors.New("dispositions must cover every finding exactly once")
		}
	}
	return nil
}

func validateAdjacent(entries []Adjacent) error {
	if len(entries) > 50 {
		return errors.New("adjacent maximum is 50 files")
	}
	seen := make(map[string]bool)
	for _, entry := range entries {
		if strings.TrimSpace(entry.File) == "" || strings.TrimSpace(entry.Reason) == "" {
			return errors.New("adjacent file and reason are required")
		}
		if entry.Rule != "1" && entry.Rule != "2a" && entry.Rule != "2b" {
			return errors.New("adjacent rule must be 1, 2a or 2b")
		}
		if seen[entry.File] {
			return errors.New("adjacent files must be unique")
		}
		seen[entry.File] = true
	}
	return nil
}

// Round messages are produced by BuildRoundMessage; only its findings section
// carries finding indices, so numbered gate output cannot create obligations.
func roundFindings(round string) []int {
	var indices []int
	inside := false
	for _, line := range strings.Split(round, "\n") {
		if strings.HasPrefix(line, "# ") {
			inside = line == "# Findings"
			continue
		}
		if !inside {
			continue
		}
		prefix, _, ok := strings.Cut(line, ". ")
		if !ok {
			continue
		}
		index, err := strconv.Atoi(prefix)
		if err == nil && index > 0 {
			indices = append(indices, index)
		}
	}
	return indices
}

func (p *PriorFinding) UnmarshalJSON(data []byte) error {
	var fields struct {
		Finding  int    `json:"finding"`
		Resolved *bool  `json:"resolved"`
		Reason   string `json:"reason"`
		Fix      string `json:"fix,omitempty"`
	}
	if err := decodeArguments(string(data), &fields); err != nil {
		return err
	}
	if fields.Resolved == nil {
		return errors.New("prior resolved must be a boolean")
	}
	p.Finding, p.Resolved, p.Reason, p.Fix = fields.Finding, *fields.Resolved, fields.Reason, fields.Fix
	return nil
}

// The count comes from the packet producer, never from numbered packet text.
func validatePrior(r Review, count int, priorFix bool) error {
	if r.Prior == nil || len(r.Prior) != count {
		return errors.New("prior must cover every previous finding exactly once")
	}
	seen := make(map[int]bool, count)
	for _, p := range r.Prior {
		if p.Finding < 1 || p.Finding > count || seen[p.Finding] {
			return errors.New("prior requires unique finding numbers in 1..N")
		}
		if err := validatePriorReason(p, priorFix); err != nil {
			return err
		}
		seen[p.Finding] = true
	}
	raised := make(map[int]int)
	for _, f := range r.Findings {
		if f.Reraises < 0 || f.Reraises > count {
			return errors.New("reraises must be a previous finding number")
		}
		if f.Reraises != 0 {
			raised[f.Reraises]++
		}
	}
	for _, p := range r.Prior {
		want := 1
		if p.Resolved {
			want = 0
		}
		if raised[p.Finding] != want {
			return errors.New("unresolved prior requires exactly one reraises; resolved prior forbids reraises")
		}
	}
	return nil
}

func validatePriorReason(p PriorFinding, priorFix bool) error {
	if strings.TrimSpace(p.Reason) == "" {
		return errors.New("prior reason is required")
	}
	if p.Fix != "" && p.Fix != "cause" && p.Fix != "symptom" {
		return errors.New("prior fix must be cause or symptom")
	}
	if priorFix && p.Resolved != (p.Fix != "") {
		return errors.New("design review requires fix for resolved prior and forbids fix for unresolved prior")
	}
	return nil
}

func validateReview(r Review, count int, priorFix ...bool) error {
	if err := validatePrior(r, count, len(priorFix) > 0 && priorFix[0]); err != nil {
		return err
	}
	if strings.TrimSpace(r.Summary) == "" || r.Findings == nil {
		return errors.New("summary and findings array are required")
	}
	blocking := 0
	for _, f := range r.Findings {
		if f.Severity != "blocking" && f.Severity != "minor" {
			return errors.New("severity must be blocking or minor")
		}
		if strings.TrimSpace(f.File) == "" || strings.TrimSpace(f.Summary) == "" || strings.TrimSpace(f.Reason) == "" || f.Line < 0 {
			return errors.New("finding requires file, summary, reason and nonnegative line")
		}
		if f.Severity == "blocking" {
			if strings.TrimSpace(f.Rule) == "" {
				return errors.New("blocking finding requires rule: the rule or principle the finding comes from")
			}
			blocking++
		}
	}
	return validateVerdict(r.Verdict, blocking)
}

func validateVerdict(verdict string, blocking int) error {
	switch verdict {
	case "pass":
		if blocking > 0 {
			return errors.New("pass cannot contain blocking findings")
		}
	case "changes_requested":
		if blocking == 0 {
			return errors.New("changes_requested requires a blocking finding")
		}
	default:
		return errors.New("verdict must be pass or changes_requested")
	}
	return nil
}
