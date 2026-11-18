package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
)

func (l *loop) finishSubmit(ctx context.Context, call codex.Item) (bool, string, error) {
	value, rejection := l.submissionArguments(ctx, call.Arguments)
	if rejection != "" {
		return false, rejection, nil
	}
	l.checkedSubmit = true
	if notice, joinErr := l.joinSubmission(ctx); notice != "" || joinErr != nil {
		return false, notice, joinErr
	}
	var err error
	if l.spec.CheckSubmit != nil {
		err = l.spec.CheckSubmit()
	}
	var notice string
	if err == nil && l.spec.Role == "implementer" && l.spec.SubmitNotice != nil {
		notice, err = l.spec.SubmitNotice(ctx, value)
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return false, "", err
		}
	}
	if err != nil {
		l.checkedSubmit = false
		return false, "submit rejected: " + err.Error(), nil
	}
	if notice != "" {
		l.pauseCalls = true
		return false, notice, nil
	}
	return l.submitAfterAnswer(ctx, value)
}

func (l *loop) joinSubmission(ctx context.Context) (string, error) {
	if l.spec.Join == nil {
		return "", nil
	}
	notice, err := l.spec.Join(ctx)
	if err != nil {
		return notice, &RunError{Failure: "internal_error", Cause: err}
	}
	l.pauseCalls = notice != ""
	return notice, nil
}

// Only argument and execution-reference validation belongs before lane join.
func (l *loop) submissionArguments(ctx context.Context, raw string) (Submit, string) {
	var value Submit
	err := decodeArguments(raw, &value)
	if err == nil {
		err = validateSubmit(value, l.spec.RoundMessage, l.spec.Lane)
	}
	if err == nil && !l.spec.Lane {
		err = validateAdjacentCommands(value.Adjacent)
	}
	if err != nil {
		return value, "submit rejected: " + err.Error()
	}
	if l.spec.CheckTestsRun != nil {
		if err := l.spec.CheckTestsRun(ctx, value.TestsRun); err != nil {
			return value, "tool_error: submit tests_run rejected: " + err.Error()
		}
	}
	return value, ""
}

func (l *loop) terminal(ctx context.Context, call codex.Item) (bool, string, error) {
	switch {
	case call.Name == "submit" && writerRole(l.spec.Role):
		return l.finishSubmit(ctx, call)
	case call.Name == "submit_cause" && l.spec.Role == "cause":
		return l.finishCause(call)
	case call.Name == "submit_review" && l.spec.Role == "reviewer":
		return l.finishReview(call)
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
			return errors.New("fixed disposition requires cause: 원인과 주인 → 원인에서 나온 찾기 기준 → allowed 전체 search → 찾은 자리와 처리(주인 한 곳에서 먼저, 아니면 범위 안 모두 함께; 범위 밖은 후속)")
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

func validateAdjacentCommands(entries []Adjacent) error {
	for _, entry := range entries {
		if entry.Rule == "2a" && len(entry.Check) > 0 {
			if err := TaskCommandPolicy(entry.Check); err != nil {
				return fmt.Errorf("adjacent check for %s: %w", entry.File, err)
			}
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

// Numbered gate output must not create finding obligations.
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
	}
	if err := decodeArguments(string(data), &fields); err != nil {
		return err
	}
	if fields.Resolved == nil {
		return errors.New("prior resolved must be a boolean")
	}
	p.Finding, p.Resolved, p.Reason = fields.Finding, *fields.Resolved, fields.Reason
	return nil
}

func (l *loop) finishReview(call codex.Item) (bool, string, error) {
	var value Review
	err := decodeArguments(call.Arguments, &value)
	if err == nil {
		err = validateReview(value, l.spec.PriorFindings)
	}
	if err == nil && l.spec.ReviewScope != nil {
		err = validateReviewScope(value, l.spec.ReviewScope)
	}
	if err != nil {
		return false, "submit_review rejected: " + err.Error(), nil
	}
	l.result.Kind, l.result.Review = "submit_review", &value
	return true, "review submitted", nil
}

func validateReviewScope(review Review, scope func(string) (bool, error)) error {
	for _, finding := range review.Findings {
		inside, err := scope(finding.File)
		if err != nil {
			return fmt.Errorf("finding file %q: %w", finding.File, err)
		}
		if inside && finding.Severity == "minor" {
			return fmt.Errorf("finding file %q is in review scope: promote it to blocking if a change is needed, or remove the finding and put the observation in the summary", finding.File)
		}
	}
	return nil
}

func (l *loop) finishCause(call codex.Item) (bool, string, error) {
	var value Cause
	err := decodeArguments(call.Arguments, &value)
	if err == nil {
		err = validatePriorEntries(value.Prior, l.spec.Cause)
	}
	if err == nil {
		for _, p := range value.Prior {
			if !p.Resolved && !strings.HasPrefix(p.Reason, "증상만 막음") {
				err = errors.New("unresolved cause reason must start with 증상만 막음")
				break
			}
		}
	}
	if err != nil {
		return false, "submit_cause rejected: " + err.Error(), nil
	}
	l.result.Kind, l.result.Cause = "submit_cause", &value
	return true, "cause submitted", nil
}

// Packet text is untrusted; only the producer supplies the authoritative numbers.
func validatePriorEntries(prior []PriorFinding, indices []int) error {
	if prior == nil || len(prior) != len(indices) {
		return errors.New("prior must cover every checked finding exactly once")
	}
	pending := make(map[int]bool, len(indices))
	for _, index := range indices {
		pending[index] = true
	}
	for _, p := range prior {
		if p.Finding < 1 || !pending[p.Finding] {
			return errors.New("prior requires unique checked finding numbers")
		}
		if strings.TrimSpace(p.Reason) == "" {
			return errors.New("prior reason is required")
		}
		delete(pending, p.Finding)
	}
	return nil
}

func validatePrior(r Review, count int) error {
	indices := make([]int, count)
	for i := range indices {
		indices[i] = i + 1
	}
	if err := validatePriorEntries(r.Prior, indices); err != nil {
		return err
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

func validateReview(r Review, count int) error {
	if err := validatePrior(r, count); err != nil {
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
			if strings.TrimSpace(f.Trigger) == "" {
				return errors.New("blocking finding requires trigger: the allowed input or situation and the steps that expose the defect")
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
