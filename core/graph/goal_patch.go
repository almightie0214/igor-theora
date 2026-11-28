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
	if !ValidGoalID(patch.ID) {
		return GoalPatch{}, &SpecError{"id", "$.id", "expected G-<n>"}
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
	patch.Add, err = parsePatchAdd(patch.ID, fields)
	if err != nil {
		return GoalPatch{}, err
	}
	patch.Update, err = parsePatchUpdate(patch.ID, fields, len(patch.Add))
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

func parsePatchAdd(goal string, fields map[string]json.RawMessage) ([]map[string]json.RawMessage, error) {
	var entries []json.RawMessage
	if err := decodeField(fields, "add", "$", &entries); err != nil {
		return nil, err
	}
	out := make([]map[string]json.RawMessage, 0, len(entries))
	allowed := []string{"id", "title", "spec", "brief", "touches", "allowed", "checks", "deps"}
	for i, entry := range entries {
		path := fmt.Sprintf("$.add[%d]", i)
		item, err := objectFields(entry, path, allowed)
		if err != nil {
			return nil, err
		}
		if _, hasID := item["id"]; hasID {
			return nil, &SpecError{"id", path + ".id", "added task must not contain id"}
		}
		if _, _, err := parseTask(goal, entry, path, i+1, false); err != nil {
			return nil, err
		}
		if err = validatePatchDeps(goal, item, "deps", path, len(entries), i+1); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}

func parsePatchUpdate(goal string, fields map[string]json.RawMessage, addCount int) ([]map[string]json.RawMessage, error) {
	var entries []json.RawMessage
	if err := decodeField(fields, "update", "$", &entries); err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	out := make([]map[string]json.RawMessage, 0, len(entries))
	allowed := []string{"id", "title", "spec", "brief", "touches", "allowed", "checks", "add_deps", "drop_deps"}
	for i, entry := range entries {
		path := fmt.Sprintf("$.update[%d]", i)
		item, err := objectFields(entry, path, allowed)
		if err != nil {
			return nil, err
		}
		task, err := parsePatchTask(goal, item, path)
		if err != nil {
			return nil, err
		}
		if seen[task.ID] {
			return nil, &SpecError{"task_duplicate", path + ".id", task.ID}
		}
		seen[task.ID] = true
		if err = validatePatchDeps(goal, item, "add_deps", path, addCount, 0); err != nil {
			return nil, err
		}
		if err = validatePatchDrops(goal, item, path); err != nil {
			return nil, err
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
	if _, ok := full["id"]; !ok {
		return Task{}, &SpecError{"id", path + ".id", "expected T-<m>"}
	}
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
	task, _, err := parseTask(goal, data, path, 1, true)
	return task, err
}

func validatePatchDrops(goal string, fields map[string]json.RawMessage, path string) error {
	if err := validatePatchDeps(goal, fields, "drop_deps", path, 0, 0); err != nil {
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

func validatePatchDeps(goal string, fields map[string]json.RawMessage, key, path string, addCount, selfOrd int) error {
	var deps []string
	if err := decodeField(fields, key, path, &deps); err != nil {
		return err
	}
	for i, dep := range deps {
		at := fmt.Sprintf("%s.%s[%d]", path, key, i)
		if err := validatePatchDep(goal, dep, at, key != "drop_deps", addCount, selfOrd); err != nil {
			return err
		}
	}
	return nil
}

func validatePatchDep(goal, dep, at string, allowOrd bool, addCount, selfOrd int) error {
	if fromGoal, from, cross := strings.Cut(dep, "/"); cross {
		if !ValidGoalID(fromGoal) || !ValidTaskID(from) || fromGoal == goal {
			return &SpecError{"deps_format", at, "expected T-<m>, 1-based add index, or other-goal G-<n>/T-<m>"}
		}
		return nil
	}
	if ValidTaskID(dep) {
		return nil
	}
	if allowOrd {
		if ord, ok := ParseOrdinal(dep); ok {
			if ord == selfOrd {
				return &SpecError{"self_dependency", at, dep}
			}
			if ord > addCount {
				return &SpecError{"missing_dependency", at, fmt.Sprintf("add index %d out of range 1..%d", ord, addCount)}
			}
			return nil
		}
	}
	return &SpecError{"deps_format", at, "expected T-<m>, 1-based add index, or G-<n>/T-<m>"}
}
