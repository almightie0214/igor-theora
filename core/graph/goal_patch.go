package graph

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"
)

type GoalPatch struct {
	ID          string
	Goal        map[string]json.RawMessage
	Add, Update []map[string]json.RawMessage
}

func ParseGoalPatch(data []byte) (GoalPatch, error) {
	fields, err := objectFields(data, "$", []string{"id", "goal", "add", "update"})
	if err != nil {
		return GoalPatch{}, err
	}
	var patch GoalPatch
	if err = decodeField(fields, "id", "$", &patch.ID); err != nil {
		return GoalPatch{}, err
	}
	if !validID(patch.ID) {
		return GoalPatch{}, &SpecError{"id", "$.id", "expected lowercase slug of 1-40 characters"}
	}
	if raw, ok := fields["goal"]; ok {
		patch.Goal, err = objectFields(raw, "$.goal", []string{"title", "spec", "summary", "defect_of", "related_goals", "design"})
		if err != nil {
			return GoalPatch{}, err
		}
		if err = validatePatchGoal(patch.ID, patch.Goal); err != nil {
			return GoalPatch{}, err
		}
	}
	seen := make(map[string]bool)
	patch.Add, err = parsePatchTasks(patch.ID, fields, "add", seen)
	if err != nil {
		return GoalPatch{}, err
	}
	patch.Update, err = parsePatchTasks(patch.ID, fields, "update", seen)
	return patch, err
}

func validatePatchGoal(id string, fields map[string]json.RawMessage) error {
	full := maps.Clone(fields)
	full["id"] = json.RawMessage(`"` + id + `"`)
	for _, key := range []string{"title", "spec"} {
		if _, ok := full[key]; !ok {
			full[key] = json.RawMessage(`"patch"`)
		}
	}
	data, err := json.Marshal(full)
	if err != nil {
		return err
	}
	if _, _, _, err = ParseGoalSpec(data); err != nil {
		if invalid, ok := err.(*SpecError); ok {
			invalid.Path = "$.goal" + strings.TrimPrefix(invalid.Path, "$")
		}
	}
	return err
}

func parsePatchTasks(goal string, fields map[string]json.RawMessage, key string, seen map[string]bool) ([]map[string]json.RawMessage, error) {
	var entries []json.RawMessage
	if err := decodeField(fields, key, "$", &entries); err != nil {
		return nil, err
	}
	var out []map[string]json.RawMessage
	allowed := []string{"id", "title", "spec", "brief", "touches", "allowed", "checks", "switch_on_merge", "deps"}
	depKey := "deps"
	if key == "update" {
		allowed[len(allowed)-1], depKey = "add_deps", "add_deps"
		allowed = append(allowed, "drop_deps")
	}
	for i, entry := range entries {
		path := fmt.Sprintf("$.%s[%d]", key, i)
		item, err := objectFields(entry, path, allowed)
		if err != nil {
			return nil, err
		}
		var task Task
		if key == "update" {
			task, err = parsePatchTask(goal, item, path)
		} else {
			task, _, err = parseTask(goal, entry, path)
		}
		if err != nil {
			return nil, err
		}
		if seen[task.ID] {
			return nil, &SpecError{"task_duplicate", path + ".id", task.ID}
		}
		seen[task.ID] = true
		if err = validatePatchDeps(goal, item, depKey, path); err != nil {
			return nil, err
		}
		if key == "update" {
			if err = validatePatchDrops(goal, item, path); err != nil {
				return nil, err
			}
		}
		out = append(out, item)
	}
	return out, nil
}

func parsePatchTask(goal string, fields map[string]json.RawMessage, path string) (Task, error) {
	// The touches/allowed relationship needs stored values for omitted fields.
	full := maps.Clone(fields)
	delete(full, "add_deps")
	delete(full, "drop_deps")
	delete(full, "allowed")
	for _, key := range []string{"title", "spec", "touches"} {
		if _, ok := full[key]; !ok {
			full[key] = json.RawMessage(`"patch"`)
			if key == "touches" {
				full[key] = json.RawMessage(`["patch"]`)
			}
		}
	}
	var allowed []string
	if err := decodeField(fields, "allowed", path, &allowed); err != nil {
		return Task{}, err
	}
	if err := validateAllowed(allowed, nil, path); err != nil {
		return Task{}, err
	}
	data, err := json.Marshal(full)
	if err != nil {
		return Task{}, err
	}
	task, _, err := parseTask(goal, data, path)
	return task, err
}

func validatePatchDrops(goal string, fields map[string]json.RawMessage, path string) error {
	if err := validatePatchDeps(goal, fields, "drop_deps", path); err != nil {
		return err
	}
	var added, dropped []string
	if err := decodeField(fields, "add_deps", path, &added); err != nil {
		return err
	}
	if err := decodeField(fields, "drop_deps", path, &dropped); err != nil {
		return err
	}
	for i, dep := range dropped {
		for _, add := range added {
			if dep == add {
				return &SpecError{"deps_format", fmt.Sprintf("%s.drop_deps[%d]", path, i), "dependency also appears in add_deps"}
			}
		}
	}
	return nil
}

func validatePatchDeps(goal string, fields map[string]json.RawMessage, key, path string) error {
	var deps []string
	if err := decodeField(fields, key, path, &deps); err != nil {
		return err
	}
	for i, dep := range deps {
		fromGoal, from, cross := strings.Cut(dep, "/")
		if !cross {
			fromGoal, from = goal, dep
		}
		if !validID(fromGoal) || !validID(from) || cross && fromGoal == goal {
			return &SpecError{"deps_format", fmt.Sprintf("%s.%s[%d]", path, key, i), "expected task id or other-goal/task"}
		}
	}
	return nil
}
