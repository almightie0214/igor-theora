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
	fields, err := objectFields(data, "$", []string{"id", "title", "spec", "summary", "defect_of", "related_goals", "design", "tasks"})
	if err != nil {
		return Goal{}, nil, nil, err
	}
	goal, err := parseIdentity(fields, "$", 40)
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
	if _, ok := fields["summary"]; ok {
		goal.SummarySet = true
		if err = decodeField(fields, "summary", "$", &goal.Summary); err != nil {
			return Goal{}, nil, nil, err
		}
		if strings.ContainsAny(goal.Summary, "\r\n") || utf8.RuneCountInString(goal.Summary) > 200 {
			return Goal{}, nil, nil, &SpecError{"summary", "$.summary", "expected 0-200 characters without line breaks"}
		}
	}
	var entries []json.RawMessage
	if err = decodeField(fields, "tasks", "$", &entries); err != nil {
		return Goal{}, nil, nil, err
	}
	tasks, edges, paths, err := parseTasks(goal.ID, entries)
	if err != nil {
		return Goal{}, nil, nil, err
	}
	if err = Validate(tasks, edges); err != nil {
		se := err.(*SpecError)
		if path, ok := paths[se.Path]; ok {
			se.Path = path
		}
		return Goal{}, nil, nil, se
	}
	return goal, tasks, edges, nil
}

func applyDefectOf(fields map[string]json.RawMessage, goal *Goal) error {
	if err := decodeField(fields, "defect_of", "$", &goal.DefectOf); err != nil {
		return err
	}
	if goal.DefectOf != "" {
		goalID, taskID, found := strings.Cut(goal.DefectOf, "/")
		if !found || !validID(goalID) || !validID(taskID) {
			return &SpecError{"defect_of", "$.defect_of", "expected goal/task"}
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
		if !validID(id) {
			return &SpecError{"related_goals", at, "expected lowercase goal slug of 1-40 characters"}
		}
		if id == goal.ID {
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
	if len(goal.Design) > 256*1024 {
		return &SpecError{Rule: "design", Path: "$.design", Detail: "expected at most 262144 bytes"}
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

func parseIdentity(fields map[string]json.RawMessage, path string, titleMax int) (Goal, error) {
	var g Goal
	for _, field := range []struct {
		key   string
		value *string
	}{{"id", &g.ID}, {"title", &g.Title}, {"spec", &g.Spec}} {
		if err := decodeField(fields, field.key, path, field.value); err != nil {
			return Goal{}, err
		}
	}
	if !validID(g.ID) {
		return Goal{}, &SpecError{"id", path + ".id", "expected lowercase slug of 1-40 characters"}
	}
	if n := utf8.RuneCountInString(g.Title); n < 1 || n > titleMax {
		return Goal{}, &SpecError{"title", path + ".title", fmt.Sprintf("expected 1-%d characters", titleMax)}
	}
	if len(g.Spec) < 1 || len(g.Spec) > 64*1024 {
		return Goal{}, &SpecError{"spec", path + ".spec", "expected 1-65536 bytes"}
	}
	return g, nil
}

func validID(id string) bool {
	if len(id) < 1 || len(id) > 40 {
		return false
	}
	for i, c := range []byte(id) {
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || i > 0 && c == '-' {
			continue
		}
		return false
	}
	return true
}

func parseTasks(goal string, entries []json.RawMessage) ([]Task, []Edge, map[string]string, error) {
	var tasks []Task
	var edges []Edge
	paths := make(map[string]string)
	for i, entry := range entries {
		path := fmt.Sprintf("$.tasks[%d]", i)
		task, deps, err := parseTask(goal, entry, path)
		if err != nil {
			return nil, nil, nil, err
		}
		paths[fmt.Sprintf("tasks[%d].id", i)] = path + ".id"
		tasks = append(tasks, task)
		for j, dep := range deps {
			depPath := fmt.Sprintf("%s.deps[%d]", path, j)
			fromGoal, from, cross := strings.Cut(dep, "/")
			if !cross {
				fromGoal, from = goal, dep
			}
			if !validID(fromGoal) || !validID(from) || cross && fromGoal == goal {
				return nil, nil, nil, &SpecError{"deps_format", depPath, "expected task id or other-goal/task"}
			}
			paths[fmt.Sprintf("edges[%d]", len(edges))] = depPath
			edges = append(edges, Edge{goal, fromGoal, from, task.ID})
		}
	}
	return tasks, edges, paths, nil
}

func parseTask(goal string, data []byte, path string) (Task, []string, error) {
	fields, err := objectFields(data, path, []string{"id", "title", "spec", "deps", "touches", "brief", "allowed", "checks", "switch_on_merge"})
	if err != nil {
		return Task{}, nil, err
	}
	identity, err := parseIdentity(fields, path, 200)
	if err != nil {
		return Task{}, nil, err
	}
	var deps, touches []string
	if err = decodeField(fields, "deps", path, &deps); err != nil {
		return Task{}, nil, err
	}
	if err = decodeField(fields, "touches", path, &touches); err != nil {
		return Task{}, nil, err
	}
	if len(touches) == 0 {
		return Task{}, nil, &SpecError{"touches_required", path + ".touches", "at least one path is required"}
	}
	if len(touches) > 50 {
		return Task{}, nil, &SpecError{"touches_count", path + ".touches", "maximum 50 paths"}
	}
	for i, touch := range touches {
		if !relativePrefix(touch) {
			return Task{}, nil, &SpecError{"touches_path", fmt.Sprintf("%s.touches[%d]", path, i), "expected relative path without .."}
		}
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
	task := Task{GoalID: goal, ID: identity.ID, Title: identity.Title, Spec: identity.Spec, Status: status, Touches: touches, Allowed: allowed, AllowedSet: allowedSet}
	if err := applyTaskBrief(fields, path, &task); err != nil {
		return Task{}, nil, err
	}
	if err := applyTaskChecks(fields, path, &task); err != nil {
		return Task{}, nil, err
	}
	if err := decodeField(fields, "switch_on_merge", path, &task.SwitchOnMerge); err != nil {
		return Task{}, nil, err
	}
	return task, deps, nil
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
			if arg == "" || strings.Contains(arg, "{affected}") {
				return &SpecError{"checks", fmt.Sprintf("%s[%d]", at, j), "expected nonempty string without {affected}"}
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
		if !relativePrefix(prefix) {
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

func relativePrefix(value string) bool {
	value = strings.ReplaceAll(value, `\`, "/")
	if value == "" || strings.HasPrefix(value, "/") || strings.ContainsAny(value, ":\x00") {
		return false
	}
	return !slices.Contains(strings.Split(value, "/"), "..")
}
