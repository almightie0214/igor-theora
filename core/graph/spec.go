package graph

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type SpecError struct {
	Rule, Path string
	Detail     string
}

func (e *SpecError) Error() string {
	return fmt.Sprintf("%s at %s: %s", e.Rule, e.Path, e.Detail)
}

type TouchesError struct {
	*SpecError
	Candidates []string
}

func (e *TouchesError) Unwrap() error { return e.SpecError }

// Use repository-head files so suggestions do not depend on local working changes.
func SuggestTouches(err error, data []byte, files []string) error {
	var invalid *SpecError
	if !errors.As(err, &invalid) || invalid.Rule != "touches_required" {
		return err
	}
	var input struct {
		Spec  string `json:"spec"`
		Tasks []struct {
			Spec string `json:"spec"`
		} `json:"tasks"`
	}
	if json.Unmarshal(data, &input) != nil {
		return err
	}
	var index int
	if _, scanErr := fmt.Sscanf(invalid.Path, "$.tasks[%d].touches", &index); scanErr != nil || index < 0 || index >= len(input.Tasks) {
		return err
	}
	paths := map[string]bool{}
	for _, file := range files {
		paths[file] = true
		for dir := path.Dir(file); dir != "." && dir != "/"; dir = path.Dir(dir) {
			paths[dir+"/"] = true
		}
	}
	var candidates []string
	seen := map[string]bool{}
	for _, spec := range []string{input.Tasks[index].Spec, input.Spec} {
		for _, candidate := range specPaths(spec, paths) {
			if !seen[candidate] && len(candidates) < 10 {
				seen[candidate] = true
				candidates = append(candidates, candidate)
			}
		}
	}
	if len(candidates) == 0 {
		return err
	}
	return &TouchesError{
		SpecError:  &SpecError{Rule: invalid.Rule, Path: invalid.Path, Detail: invalid.Detail + "; 후보: " + strings.Join(candidates, ", ")},
		Candidates: candidates,
	}
}

func specPaths(spec string, paths map[string]bool) []string {
	type match struct {
		at   int
		name string
	}
	var matches []match
	for name := range paths {
		for start := 0; start < len(spec); {
			at := strings.Index(spec[start:], name)
			if at < 0 || name == "" {
				break
			}
			at += start
			end := at + len(name)
			left, _ := utf8.DecodeLastRuneInString(spec[:at])
			right, _ := utf8.DecodeRuneInString(spec[end:])
			if !specPathRune(left) && !specPathRune(right) {
				matches = append(matches, match{at, name})
				break
			}
			start = end
		}
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].at == matches[j].at {
			return matches[i].name < matches[j].name
		}
		return matches[i].at < matches[j].at
	})
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		out = append(out, m.name)
	}
	return out
}

func specPathRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune(`/\._-`, r)
}

func ParseGoalSpec(data []byte) (Goal, []Task, []Edge, error) {
	return parseGoalSpec(data, true, false, false)
}

func ParseNewGoalSpec(data []byte) (Goal, []Task, []Edge, error) {
	return parseGoalSpec(data, false, true, false)
}

func ParseDraftGoalSpec(data []byte) (Goal, []Task, []Edge, error) {
	return parseGoalSpec(data, true, true, true)
}

func parseGoalSpec(data []byte, allowID, requireNewTasks, allowOmittedRegistered bool) (Goal, []Task, []Edge, error) {
	fields, err := objectFields(data, "$", []string{"id", "title", "spec", "summary", "defect_of", "related_goals", "design", "tasks"})
	if err != nil {
		return Goal{}, nil, nil, err
	}
	goal, err := parseGoalIdentity(fields, "$", allowID)
	if err != nil {
		return Goal{}, nil, nil, err
	}
	if err = applyDefectOf(fields, &goal); err != nil {
		return Goal{}, nil, nil, err
	}
	if err = applyRelatedGoals(fields, &goal); err != nil {
		return Goal{}, nil, nil, err
	}
	if err = applyDesign(fields, &goal); err != nil {
		return Goal{}, nil, nil, err
	}
	if err = applySummary(fields, &goal); err != nil {
		return Goal{}, nil, nil, err
	}
	var entries []json.RawMessage
	if err = decodeField(fields, "tasks", "$", &entries); err != nil {
		return Goal{}, nil, nil, err
	}
	if requireNewTasks && goal.ID == "" && len(entries) == 0 {
		return Goal{}, nil, nil, &SpecError{"tasks_required", "$.tasks", "at least one task is required"}
	}
	tasks, edges, paths, err := parseTasks(goal.ID, entries, allowID && goal.ID != "")
	if err != nil {
		return Goal{}, nil, nil, err
	}
	if err = validateGraph(tasks, edges, allowOmittedRegistered); err != nil {
		se := err.(*SpecError)
		if path, ok := paths[se.Path]; ok {
			se.Path = path
		}
		return Goal{}, nil, nil, se
	}
	return goal, tasks, edges, nil
}

func applySummary(fields map[string]json.RawMessage, goal *Goal) error {
	if _, ok := fields["summary"]; !ok {
		return nil
	}
	goal.SummarySet = true
	if err := decodeField(fields, "summary", "$", &goal.Summary); err != nil {
		return err
	}
	if strings.ContainsAny(goal.Summary, "\r\n") || utf8.RuneCountInString(goal.Summary) > 200 {
		return &SpecError{"summary", "$.summary", "expected 0-200 characters without line breaks"}
	}
	return nil
}

func applyDefectOf(fields map[string]json.RawMessage, goal *Goal) error {
	if err := decodeField(fields, "defect_of", "$", &goal.DefectOf); err != nil {
		return err
	}
	if goal.DefectOf != "" {
		if _, ok := ParseTaskRef(goal.DefectOf); !ok {
			return &SpecError{"defect_of", "$.defect_of", "expected G-<n>/T-<m>"}
		}
	}
	return nil
}

func applyRelatedGoals(fields map[string]json.RawMessage, goal *Goal) error {
	if err := decodeField(fields, "related_goals", "$", &goal.RelatedGoals); err != nil {
		return err
	}
	seen := make(map[string]bool)
	for i, id := range goal.RelatedGoals {
		at := fmt.Sprintf("$.related_goals[%d]", i)
		if !ValidGoalID(id) {
			return &SpecError{"related_goals", at, "expected G-<n>"}
		}
		if goal.ID != "" && id == goal.ID {
			return &SpecError{"related_goals", at, "cannot refer to itself"}
		}
		if seen[id] {
			return &SpecError{"related_goals", at, "duplicate goal"}
		}
		seen[id] = true
	}
	return nil
}

func applyDesign(fields map[string]json.RawMessage, goal *Goal) error {
	if _, ok := fields["design"]; !ok {
		return nil
	}
	goal.DesignSet = true
	if err := decodeField(fields, "design", "$", &goal.Design); err != nil {
		return err
	}
	return nil
}

func objectFields(data []byte, path string, allowed []string) (map[string]json.RawMessage, error) {
	if !utf8.Valid(data) {
		return nil, &SpecError{"json_syntax", path, "invalid UTF-8"}
	}
	d := json.NewDecoder(bytes.NewReader(data))
	token, err := d.Token()
	if err != nil {
		return nil, &SpecError{"json_syntax", path, err.Error()}
	}
	if token != json.Delim('{') {
		return nil, &SpecError{"json_type", path, "expected object"}
	}
	fields := make(map[string]json.RawMessage)
	for d.More() {
		token, err = d.Token()
		if err != nil {
			return nil, &SpecError{"json_syntax", path, err.Error()}
		}
		key := token.(string)
		if !slices.Contains(allowed, key) {
			return nil, &SpecError{"unknown_key", path + "." + key, "unknown field"}
		}
		if _, ok := fields[key]; ok {
			return nil, &SpecError{"duplicate_key", path + "." + key, "repeated field"}
		}
		var raw json.RawMessage
		if err = d.Decode(&raw); err != nil {
			return nil, &SpecError{"json_syntax", path + "." + key, err.Error()}
		}
		fields[key] = raw
	}
	if _, err = d.Token(); err != nil {
		return nil, &SpecError{"json_syntax", path, err.Error()}
	}
	if _, err = d.Token(); err != io.EOF {
		return nil, &SpecError{"json_syntax", path, "expected end of document"}
	}
	return fields, nil
}

func decodeField(fields map[string]json.RawMessage, key, path string, target any) error {
	raw, ok := fields[key]
	if !ok {
		return nil
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return &SpecError{"json_type", path + "." + key, "null is not a field value"}
	}
	if err := json.Unmarshal(raw, target); err != nil {
		return &SpecError{"json_type", path + "." + key, err.Error()}
	}
	return nil
}

func parseGoalIdentity(fields map[string]json.RawMessage, path string, allowID bool) (Goal, error) {
	var g Goal
	if _, hasID := fields["id"]; hasID {
		if !allowID {
			return Goal{}, &SpecError{"id", path + ".id", "new goal card must not contain id"}
		}
		if err := decodeField(fields, "id", path, &g.ID); err != nil {
			return Goal{}, err
		}
		if !ValidGoalID(g.ID) {
			return Goal{}, &SpecError{"id", path + ".id", "expected G-<n>"}
		}
	}
	if err := parseTitleAndSpec(fields, path, 40, &g.Title, &g.Spec); err != nil {
		return Goal{}, err
	}
	return g, nil
}

func parseTitleAndSpec(fields map[string]json.RawMessage, path string, titleMax int, title, spec *string) error {
	if err := decodeField(fields, "title", path, title); err != nil {
		return err
	}
	if err := decodeField(fields, "spec", path, spec); err != nil {
		return err
	}
	if n := utf8.RuneCountInString(*title); n < 1 || n > titleMax {
		return &SpecError{"title", path + ".title", fmt.Sprintf("expected 1-%d characters", titleMax)}
	}
	if len(*spec) < 1 || len(*spec) > 64*1024 {
		return &SpecError{"spec", path + ".spec", "expected 1-65536 bytes"}
	}
	return nil
}

func parseTasks(goal string, entries []json.RawMessage, allowTaskID bool) ([]Task, []Edge, map[string]string, error) {
	var tasks []Task
	var edges []Edge
	paths := make(map[string]string)
	for i, entry := range entries {
		path := fmt.Sprintf("$.tasks[%d]", i)
		task, deps, err := parseTask(goal, entry, path, i+1, allowTaskID)
		if err != nil {
			return nil, nil, nil, err
		}
		paths[fmt.Sprintf("tasks[%d].id", i)] = path + ".id"
		tasks = append(tasks, task)
		for j, dep := range deps {
			depPath := fmt.Sprintf("%s.deps[%d]", path, j)
			edge, err := parseTaskEdge(goal, task.ID, dep, depPath, len(entries))
			if err != nil {
				return nil, nil, nil, err
			}
			paths[fmt.Sprintf("edges[%d]", len(edges))] = depPath
			edges = append(edges, edge)
		}
	}
	return tasks, edges, paths, nil
}

func parseTaskEdge(goal, to, dep, depPath string, taskCount int) (Edge, error) {
	if fromGoal, from, cross := strings.Cut(dep, "/"); cross {
		if !ValidGoalID(fromGoal) || !ValidTaskID(from) || (goal != "" && fromGoal == goal) {
			return Edge{}, &SpecError{"deps_format", depPath, "expected 1-based task index, T-<m>, or other-goal G-<n>/T-<m>"}
		}
		return Edge{GoalID: goal, FromGoal: fromGoal, From: from, To: to}, nil
	}
	if ord, ok := ParseOrdinal(dep); ok {
		if ord > taskCount {
			return Edge{}, &SpecError{"missing_dependency", depPath, fmt.Sprintf("task index %d out of range 1..%d", ord, taskCount)}
		}
		return Edge{GoalID: goal, FromGoal: goal, From: dep, To: to}, nil
	}
	if goal != "" && ValidTaskID(dep) {
		return Edge{GoalID: goal, FromGoal: goal, From: dep, To: to}, nil
	}
	return Edge{}, &SpecError{"deps_format", depPath, "expected 1-based task index, T-<m>, or G-<n>/T-<m>"}
}

func parseTaskID(fields map[string]json.RawMessage, path string, ordinal int, allowID bool) (string, error) {
	if _, hasID := fields["id"]; !hasID {
		return strconv.Itoa(ordinal), nil
	}
	if !allowID {
		return "", &SpecError{"id", path + ".id", "new goal task must not contain id"}
	}
	var id string
	if err := decodeField(fields, "id", path, &id); err != nil {
		return "", err
	}
	if !ValidTaskID(id) {
		return "", &SpecError{"id", path + ".id", "expected T-<m>"}
	}
	return id, nil
}

func parseTask(goal string, data []byte, path string, ordinal int, allowID bool) (Task, []string, error) {
	fields, err := objectFields(data, path, []string{"id", "title", "spec", "deps", "touches", "brief", "allowed", "checks"})
	if err != nil {
		return Task{}, nil, err
	}
	id, err := parseTaskID(fields, path, ordinal, allowID)
	if err != nil {
		return Task{}, nil, err
	}
	var title, spec string
	if err = parseTitleAndSpec(fields, path, 200, &title, &spec); err != nil {
		return Task{}, nil, err
	}
	var deps, touches []string
	if err = decodeField(fields, "deps", path, &deps); err != nil {
		return Task{}, nil, err
	}
	if err = decodeField(fields, "touches", path, &touches); err != nil {
		return Task{}, nil, err
	}
	if err = validateTouches(touches, path); err != nil {
		return Task{}, nil, err
	}
	var allowed []string
	if err = decodeField(fields, "allowed", path, &allowed); err != nil {
		return Task{}, nil, err
	}
	if err = validateAllowed(allowed, touches, path); err != nil {
		return Task{}, nil, err
	}
	_, allowedSet := fields["allowed"]
	status := ReadyStatus
	if len(deps) > 0 {
		status = Pending
	}
	task := Task{GoalID: goal, ID: id, Title: title, Spec: spec, Status: status, Touches: touches, Allowed: allowed, AllowedSet: allowedSet}
	if err := applyTaskBrief(fields, path, &task); err != nil {
		return Task{}, nil, err
	}
	if err := applyTaskChecks(fields, path, &task); err != nil {
		return Task{}, nil, err
	}
	return task, deps, nil
}

func validateTouches(touches []string, path string) error {
	if len(touches) == 0 {
		return &SpecError{"touches_required", path + ".touches", "at least one path is required"}
	}
	if len(touches) > 50 {
		return &SpecError{"touches_count", path + ".touches", "maximum 50 paths"}
	}
	for i, touch := range touches {
		if !RelativePrefix(touch) {
			return &SpecError{"touches_path", fmt.Sprintf("%s.touches[%d]", path, i), "expected relative path without .."}
		}
	}
	return nil
}

func applyTaskBrief(fields map[string]json.RawMessage, path string, task *Task) error {
	if raw, ok := fields["brief"]; ok {
		task.BriefSet = true
		if !bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			if err := checkBrief(raw, path+".brief"); err != nil {
				return err
			}
			task.Brief = string(raw)
		}
	}
	return nil
}

func applyTaskChecks(fields map[string]json.RawMessage, path string, task *Task) error {
	raw, ok := fields["checks"]
	if !ok {
		return nil
	}
	var checks [][]string
	if err := decodeField(fields, "checks", path, &checks); err != nil {
		return err
	}
	path += ".checks"
	if len(checks) > 8 {
		return &SpecError{"checks", path, "maximum 8 commands"}
	}
	size := 0
	for i, argv := range checks {
		at := fmt.Sprintf("%s[%d]", path, i)
		if len(argv) == 0 {
			return &SpecError{"checks", at, "expected nonempty argv"}
		}
		for j, arg := range argv {
			size += len(arg)
			if arg == "" {
				return &SpecError{"checks", fmt.Sprintf("%s[%d]", at, j), "expected nonempty string"}
			}
		}
	}
	if size > 4096 {
		return &SpecError{"checks", path, "maximum 4096 argument bytes"}
	}
	task.Checks, task.ChecksRaw = checks, string(raw)
	return nil
}

func checkBrief(raw []byte, path string) error {
	keys := []string{"why", "what", "how"}
	fields, err := objectFields(raw, path, keys)
	if err != nil {
		return err
	}
	for _, key := range keys {
		var value string
		if err := decodeField(fields, key, path, &value); err != nil {
			return err
		}
		if n := utf8.RuneCountInString(value); n < 1 || n > 400 || strings.ContainsAny(value, "\r\n") {
			return &SpecError{"brief", path + "." + key, "expected 1-400 characters without line breaks"}
		}
	}
	return nil
}

func validateAllowed(allowed, touches []string, path string) error {
	if len(allowed) > 100 {
		return &SpecError{"allowed_count", path + ".allowed", "maximum 100 paths"}
	}
	for i, prefix := range allowed {
		if !RelativePrefix(prefix) {
			return &SpecError{"allowed_path", fmt.Sprintf("%s.allowed[%d]", path, i), "expected relative path without .."}
		}
	}
	for i, touch := range touches {
		if len(allowed) > 0 && !CoversPath(allowed, touch) {
			return &SpecError{"touches_outside_allowed", fmt.Sprintf("%s.touches[%d]", path, i), "touch is outside allowed paths"}
		}
	}
	return nil
}

func CoversPath(prefixes []string, value string) bool {
	for _, prefix := range prefixes {
		if strings.HasPrefix(normalizedPrefix(value), normalizedPrefix(prefix)) {
			return true
		}
	}
	return false
}

// RelativePrefix reports whether value is a repository-relative path without .. components.
func RelativePrefix(value string) bool {
	value = strings.ReplaceAll(value, `\`, "/")
	if value == "" || strings.HasPrefix(value, "/") || strings.ContainsAny(value, ":\x00") {
		return false
	}
	return !slices.Contains(strings.Split(value, "/"), "..")
}
