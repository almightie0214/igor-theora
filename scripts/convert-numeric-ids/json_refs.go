package main

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/store"
)

func mapGoalTask(oldGoal, oldTask string, plan *migrationPlan) (string, string, error) {
	newGoal, ok := plan.goalMap[oldGoal]
	if !ok {
		return "", "", fmt.Errorf("unknown goal %q", oldGoal)
	}
	newTask, ok := plan.taskMap[taskKey{oldGoal, oldTask}]
	if !ok {
		return "", "", fmt.Errorf("unknown task %s/%s", oldGoal, oldTask)
	}
	return newGoal, newTask, nil
}

func mapOptionalTaskRef(ref string, plan *migrationPlan) (string, error) {
	if ref == "" {
		return "", nil
	}
	g, t, ok := strings.Cut(ref, "/")
	if !ok {
		return "", fmt.Errorf("invalid task ref %q", ref)
	}
	newGoal, newTask, err := mapGoalTask(g, t, plan)
	if err != nil {
		return "", err
	}
	return newGoal + "/" + newTask, nil
}

func mapRelatedGoalsJSON(raw string, plan *migrationPlan) (string, error) {
	if raw == "" || raw == "[]" {
		return "[]", nil
	}
	var ids []string
	if err := json.Unmarshal([]byte(raw), &ids); err != nil {
		return "", err
	}
	for i, id := range ids {
		mapped, ok := plan.goalMap[id]
		if !ok {
			return "", fmt.Errorf("unknown related goal %q", id)
		}
		ids[i] = mapped
	}
	out, err := json.Marshal(ids)
	return string(out), err
}

func mapCompareJSON(raw string, plan *migrationPlan) (string, error) {
	if raw == "" {
		return "", nil
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &obj); err != nil {
		return "", err
	}
	if srcRaw, ok := obj["source"]; ok {
		var src string
		if err := json.Unmarshal(srcRaw, &src); err == nil && src != "" {
			mapped, err := mapOptionalTaskRef(src, plan)
			if err != nil {
				return "", err
			}
			obj["source"], _ = json.Marshal(mapped)
		}
	}
	out, err := json.Marshal(obj)
	return string(out), err
}

func mapChatMarkKey(key string, plan *migrationPlan) (string, error) {
	rest, ok := strings.CutPrefix(key, "handover:")
	if !ok {
		return key, nil
	}
	ref, runStr, ok := strings.Cut(rest, ":")
	if !ok {
		return "", fmt.Errorf("invalid handover key %q", key)
	}
	mapped, err := mapOptionalTaskRef(ref, plan)
	if err != nil {
		return "", err
	}
	return "handover:" + mapped + ":" + runStr, nil
}

func mapWorktreePath(path string, plan *migrationPlan) string {
	prefix, base := splitLastPathSep(path)
	mapped, ok := mapAttemptDirName(base, plan)
	if !ok {
		return path
	}
	return prefix + mapped
}

func mapSalvagePath(path string, plan *migrationPlan) string {
	prefix, base := splitLastPathSep(path)
	mapped, ok := mapSalvageFilename(base, plan)
	if !ok {
		return path
	}
	return prefix + mapped
}

func mapSalvageFilename(name string, plan *migrationPlan) (string, bool) {
	stem, ok := strings.CutSuffix(name, ".patch")
	if !ok {
		return "", false
	}
	suffix := ".patch"
	if idx := strings.LastIndex(stem, "-r"); idx > 0 && isPositiveDigits(stem[idx+2:]) {
		suffix = stem[idx:] + suffix
		stem = stem[:idx]
	}
	mapped, ok := mapAttemptDirName(stem, plan)
	if !ok {
		return "", false
	}
	return mapped + suffix, true
}

func mapAttemptDirName(name string, plan *migrationPlan) (string, bool) {
	idx := strings.LastIndex(name, "--a")
	if idx <= 0 || !isPositiveDigits(name[idx+3:]) {
		return "", false
	}
	attempt := name[idx+3:]
	head := name[:idx]
	if parts := strings.Split(head, "--"); len(parts) == 2 {
		if newGoal, ok1 := plan.goalMap[parts[0]]; ok1 {
			if newTask, ok2 := plan.taskMap[taskKey{parts[0], parts[1]}]; ok2 {
				return fmt.Sprintf("%s--%s--a%s", newGoal, newTask, attempt), true
			}
		}
	}
	for k, newTask := range plan.taskMap {
		if head == k.goal+"--"+k.task {
			if newGoal, ok := plan.goalMap[k.goal]; ok {
				return fmt.Sprintf("%s--%s--a%s", newGoal, newTask, attempt), true
			}
		}
	}
	return "", false
}

func mapAssetRootPath(path string, plan *migrationPlan) string {
	sep := "/"
	if strings.Contains(path, `\`) {
		sep = `\`
	}
	marker := ".theora" + sep + "agent-assets" + sep
	idx := strings.LastIndex(path, marker)
	if idx < 0 {
		return path
	}
	tail := path[idx+len(marker):]
	parts := strings.Split(tail, sep)
	if len(parts) < 2 {
		return path
	}
	newGoal, ok1 := plan.goalMap[parts[0]]
	newTask, ok2 := plan.taskMap[taskKey{parts[0], parts[1]}]
	if !ok1 || !ok2 {
		return path
	}
	parts[0], parts[1] = newGoal, newTask
	return path[:idx+len(marker)] + strings.Join(parts, sep)
}

func convertRunResult(stage, oldGoal string, runID int64, raw string, plan *migrationPlan) (string, error) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &obj); err != nil {
		return raw, nil
	}
	if obj == nil {
		return raw, nil
	}
	rewriteSalvageField(obj, plan)
	var err error
	switch stage {
	case "check":
		err = convertCheckResult(obj, plan)
	case "goal_review":
		err = convertGoalReviewResult(obj, oldGoal, plan)
	case "design_review":
		err = convertDesignReviewResult(obj, runID, plan)
	case "design":
		err = convertDesignRunResult(obj, runID, plan)
	case "capture":
		rewriteAssetRootField(obj, "asset_root", plan)
	case "advisor":
		err = convertAdvisorSplitField(obj, oldGoal, plan)
	}
	if err != nil {
		return "", err
	}
	out, err := json.Marshal(obj)
	return string(out), err
}

func rewriteSalvageField(obj map[string]json.RawMessage, plan *migrationPlan) {
	raw, ok := obj["salvage_patch"]
	if !ok {
		return
	}
	var path string
	if json.Unmarshal(raw, &path) == nil && path != "" {
		obj["salvage_patch"], _ = json.Marshal(mapSalvagePath(path, plan))
	}
}

func rewriteAssetRootField(obj map[string]json.RawMessage, key string, plan *migrationPlan) {
	raw, ok := obj[key]
	if !ok {
		return
	}
	var path string
	if json.Unmarshal(raw, &path) == nil && path != "" {
		obj[key], _ = json.Marshal(mapAssetRootPath(path, plan))
	}
}

func convertCheckResult(obj map[string]json.RawMessage, plan *migrationPlan) error {
	raw, ok := obj["goal"]
	if !ok {
		return nil
	}
	var goal string
	if err := json.Unmarshal(raw, &goal); err != nil || goal == "" {
		return nil
	}
	mapped, ok := plan.goalMap[goal]
	if !ok {
		return fmt.Errorf("unknown check goal %q", goal)
	}
	obj["goal"], _ = json.Marshal(mapped)
	return nil
}

func convertGoalReviewResult(obj map[string]json.RawMessage, oldGoal string, plan *migrationPlan) error {
	if raw, ok := obj["added_task"]; ok {
		var task string
		if json.Unmarshal(raw, &task) == nil && task != "" {
			mapped, ok := plan.taskMap[taskKey{oldGoal, task}]
			if !ok {
				return fmt.Errorf("unknown goal_review added_task %s/%s", oldGoal, task)
			}
			obj["added_task"], _ = json.Marshal(mapped)
		}
	}
	rawMissed, ok := obj["missed"]
	if !ok {
		return nil
	}
	var missed []map[string]json.RawMessage
	if err := json.Unmarshal(rawMissed, &missed); err != nil {
		return nil
	}
	for _, m := range missed {
		var task string
		if json.Unmarshal(m["task"], &task) == nil && task != "" {
			mapped, ok := plan.taskMap[taskKey{oldGoal, task}]
			if !ok {
				return fmt.Errorf("unknown goal_review missed task %s/%s", oldGoal, task)
			}
			m["task"], _ = json.Marshal(mapped)
		}
	}
	obj["missed"], _ = json.Marshal(missed)
	return nil
}

func convertDesignReviewResult(obj map[string]json.RawMessage, runID int64, plan *migrationPlan) error {
	raw, ok := obj["goal"]
	if !ok {
		return nil
	}
	var oldDraft string
	if err := json.Unmarshal(raw, &oldDraft); err != nil || oldDraft == "" {
		return nil
	}
	draftID, err := resolveDraftIDForRun(runID, oldDraft, plan)
	if err != nil {
		return err
	}
	delete(obj, "goal")
	obj["draft"], _ = json.Marshal(draftID)
	return nil
}

func convertDesignRunResult(obj map[string]json.RawMessage, runID int64, plan *migrationPlan) error {
	raw, ok := obj["draft_action"]
	if !ok || string(raw) == "null" {
		return nil
	}
	var action map[string]json.RawMessage
	if err := json.Unmarshal(raw, &action); err != nil {
		return nil
	}
	goalRaw, ok := action["goal"]
	if !ok {
		return nil
	}
	var oldDraft string
	if err := json.Unmarshal(goalRaw, &oldDraft); err != nil || oldDraft == "" {
		return nil
	}
	draftID, err := resolveDraftIDForRun(runID, oldDraft, plan)
	if err != nil {
		return err
	}
	delete(action, "goal")
	action["draft"], _ = json.Marshal(draftID)
	obj["draft_action"], _ = json.Marshal(action)
	return nil
}

func resolveDraftIDForRun(runID int64, oldDraft string, plan *migrationPlan) (string, error) {
	if chatID, ok := plan.chatByRun[runID]; ok {
		if draftID, found := plan.draftMap[draftKey{chatID, oldDraft}]; found {
			return draftID, nil
		}
		return "", fmt.Errorf("draft %q not found in chat %d for run %d", oldDraft, chatID, runID)
	}
	if draftID, ok := plan.draftChatOnly[oldDraft]; ok {
		return draftID, nil
	}
	// Orphaned run belonging to a deleted design chat cannot be resolved to a live chat draft.
	return "D-1", nil
}

func convertAdvisorSplitJSON(raw, oldGoal string, plan *migrationPlan) (string, error) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &obj); err != nil || obj == nil {
		return raw, nil
	}
	if err := convertAdvisorSplitField(obj, oldGoal, plan); err != nil {
		return "", err
	}
	out, err := json.Marshal(obj)
	return string(out), err
}

func convertAdvisorSplitField(obj map[string]json.RawMessage, oldGoal string, plan *migrationPlan) error {
	raw, ok := obj["split"]
	if !ok || string(raw) == "null" {
		return nil
	}
	var split map[string]json.RawMessage
	if err := json.Unmarshal(raw, &split); err != nil {
		return err
	}
	rawTasks, ok := split["tasks"]
	if !ok {
		return nil
	}
	var tasks []map[string]json.RawMessage
	if err := json.Unmarshal(rawTasks, &tasks); err != nil {
		return err
	}
	localOrd := map[string]string{}
	for i, task := range tasks {
		var oldID string
		if idRaw, has := task["id"]; has && json.Unmarshal(idRaw, &oldID) == nil && oldID != "" {
			localOrd[oldID] = strconv.Itoa(i + 1)
		}
		delete(task, "id")
	}
	for _, task := range tasks {
		if err := rewriteTaskDepsField(task, oldGoal, localOrd, plan); err != nil {
			return err
		}
	}
	split["tasks"], _ = json.Marshal(tasks)
	obj["split"], _ = json.Marshal(split)
	return nil
}

func convertEventNote(payload string, plan *migrationPlan) (string, error) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(payload), &obj); err != nil || obj == nil {
		return payload, nil
	}
	changed, err := rewriteCheckNoteGoals(obj, plan)
	if err != nil {
		return "", err
	}
	if rewriteSalvageNote(obj, plan) {
		changed = true
	}
	if rewriteAssetRequestNote(obj, plan) {
		changed = true
	}
	if rewriteWikiGoalsNote(obj, plan) {
		changed = true
	}
	if !changed {
		return payload, nil
	}
	out, err := json.Marshal(obj)
	return string(out), err
}

func rewriteCheckNoteGoals(obj map[string]json.RawMessage, plan *migrationPlan) (bool, error) {
	changed := false
	for _, key := range []string{"landing_check_request", "landing_check"} {
		raw, ok := obj[key]
		if !ok {
			continue
		}
		var goal string
		if json.Unmarshal(raw, &goal) != nil || goal == "" {
			continue
		}
		mapped, ok := plan.goalMap[goal]
		if !ok {
			return false, fmt.Errorf("unknown %s goal %q", key, goal)
		}
		obj[key], _ = json.Marshal(mapped)
		changed = true
	}
	return changed, nil
}

func rewriteSalvageNote(obj map[string]json.RawMessage, plan *migrationPlan) bool {
	raw, ok := obj["salvage_patch"]
	if !ok {
		return false
	}
	var path string
	if json.Unmarshal(raw, &path) != nil || path == "" {
		return false
	}
	next := mapSalvagePath(path, plan)
	if next == path {
		return false
	}
	obj["salvage_patch"], _ = json.Marshal(next)
	return true
}

func rewriteAssetRequestNote(obj map[string]json.RawMessage, plan *migrationPlan) bool {
	raw, ok := obj["asset_request"]
	if !ok {
		return false
	}
	var req map[string]json.RawMessage
	if json.Unmarshal(raw, &req) != nil || req == nil {
		return false
	}
	before := string(req["root"])
	rewriteAssetRootField(req, "root", plan)
	if string(req["root"]) == before {
		return false
	}
	obj["asset_request"], _ = json.Marshal(req)
	return true
}

func rewriteWikiGoalsNote(obj map[string]json.RawMessage, plan *migrationPlan) bool {
	raw, ok := obj["wiki_goals"]
	if !ok {
		return false
	}
	var goals []string
	if json.Unmarshal(raw, &goals) != nil || len(goals) == 0 {
		return false
	}
	changed := false
	for i, g := range goals {
		if mapped, ok := plan.goalMap[g]; ok && mapped != g {
			goals[i] = mapped
			changed = true
		}
	}
	if changed {
		obj["wiki_goals"], _ = json.Marshal(goals)
	}
	return changed
}

func convertAttemptAdviceSituation(raw string, plan *migrationPlan, transitions map[int64]adviceHashTransition) (string, bool, error) {
	var advice store.AttemptAdvice
	if err := json.Unmarshal([]byte(raw), &advice); err != nil {
		return raw, false, nil
	}
	if advice.SourceRun <= 0 || advice.Goal == "" || advice.Task == "" || advice.DefinitionHash == "" {
		return raw, false, nil
	}
	newGoal, newTask, err := mapGoalTask(advice.Goal, advice.Task, plan)
	if err != nil {
		return "", false, err
	}
	advice.Goal = newGoal
	advice.Task = newTask
	if tr, ok := transitions[advice.SourceRun]; ok && advice.DefinitionHash == tr.oldCurrent {
		advice.DefinitionHash = tr.newCurrent
	}
	out, err := json.Marshal(advice)
	return string(out), true, err
}

func splitLastPathSep(p string) (string, string) {
	idx := strings.LastIndexAny(p, `/\`)
	if idx < 0 {
		return "", p
	}
	return p[:idx+1], p[idx+1:]
}

func isPositiveDigits(s string) bool {
	if len(s) == 0 || s[0] < '1' || s[0] > '9' {
		return false
	}
	for i := 1; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
