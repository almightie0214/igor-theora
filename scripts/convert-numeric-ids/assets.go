package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
)

func checkAssetConflicts(projectDir string, plan *migrationPlan) error {
	theora := filepath.Join(projectDir, ".theora")
	for _, sub := range []string{"decisions", "goal-review", "evidence", "agent-assets", "web"} {
		if err := checkGoalDirConflicts(filepath.Join(theora, sub), plan); err != nil {
			return err
		}
	}
	if err := checkLessonsConflicts(filepath.Join(theora, "lessons"), plan); err != nil {
		return err
	}
	if err := checkAttemptDirConflicts(filepath.Join(theora, "outputs"), plan); err != nil {
		return err
	}
	if err := checkSalvageConflicts(filepath.Join(theora, "salvage"), plan); err != nil {
		return err
	}
	return checkInboxDismissedValid(filepath.Join(theora, "data", "inbox-dismissed.json"))
}

func checkInboxDismissedValid(path string) error {
	data, err := fileio.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var keys []string
	if err := json.Unmarshal(data, &keys); err != nil {
		return fmt.Errorf("decode inbox-dismissed.json: %w", err)
	}
	return nil
}

func checkGoalDirConflicts(dir string, plan *migrationPlan) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		newGoal, ok := plan.goalMap[entry.Name()]
		if !ok || newGoal == entry.Name() {
			continue
		}
		if _, err := os.Lstat(filepath.Join(dir, newGoal)); !os.IsNotExist(err) {
			return fmt.Errorf("target asset path already exists: %s", filepath.Join(dir, newGoal))
		}
	}
	return nil
}

func checkLessonsConflicts(dir string, plan *migrationPlan) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".pairs.md") {
			continue
		}
		oldGoal := strings.TrimSuffix(entry.Name(), ".pairs.md")
		newGoal, ok := plan.goalMap[oldGoal]
		if !ok || newGoal == oldGoal {
			continue
		}
		target := filepath.Join(dir, newGoal+".pairs.md")
		if _, err := os.Lstat(target); !os.IsNotExist(err) {
			return fmt.Errorf("target lessons file already exists: %s", target)
		}
	}
	return nil
}

func checkAttemptDirConflicts(dir string, plan *migrationPlan) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		mapped, ok := mapAttemptDirName(entry.Name(), plan)
		if !ok || mapped == entry.Name() {
			continue
		}
		if _, err := os.Lstat(filepath.Join(dir, mapped)); !os.IsNotExist(err) {
			return fmt.Errorf("target output path already exists: %s", filepath.Join(dir, mapped))
		}
	}
	return nil
}

func checkSalvageConflicts(dir string, plan *migrationPlan) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		mapped, ok := mapSalvageFilename(entry.Name(), plan)
		if !ok || mapped == entry.Name() {
			continue
		}
		if _, err := os.Lstat(filepath.Join(dir, mapped)); !os.IsNotExist(err) {
			return fmt.Errorf("target salvage file already exists: %s", filepath.Join(dir, mapped))
		}
	}
	return nil
}

func convertAssets(projectDir, homeDir string, plan *migrationPlan) error {
	theora := filepath.Join(projectDir, ".theora")
	steps := []func() error{
		func() error { return convertLocalLessons(filepath.Join(theora, "lessons"), plan) },
		func() error { return convertSharedLessons(projectDir, homeDir, plan) },
		func() error { return convertRetroCards(filepath.Join(theora, "retro", "cards"), plan) },
		func() error { return convertDecisionsDir(filepath.Join(theora, "decisions"), plan) },
		func() error { return convertGoalSubdir(filepath.Join(theora, "goal-review"), plan) },
		func() error { return convertEvidenceDir(filepath.Join(theora, "evidence"), plan) },
		func() error { return convertGoalTaskSubdir(filepath.Join(theora, "agent-assets"), plan) },
		func() error { return convertGoalTaskSubdir(filepath.Join(theora, "web"), plan) },
		func() error { return convertOutputsDir(filepath.Join(theora, "outputs"), plan) },
		func() error { return convertSalvageDir(filepath.Join(theora, "salvage"), plan) },
		func() error {
			return convertInboxDismissed(filepath.Join(theora, "data", "inbox-dismissed.json"), plan)
		},
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

func convertLocalLessons(dir string, plan *migrationPlan) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() || (entry.Name() != "pairs.md" && !strings.HasSuffix(entry.Name(), ".pairs.md")) {
			continue
		}
		src := filepath.Join(dir, entry.Name())
		if err := rewritePairsFile(src, "", plan); err != nil {
			return err
		}
		if strings.HasSuffix(entry.Name(), ".pairs.md") {
			oldGoal := strings.TrimSuffix(entry.Name(), ".pairs.md")
			if newGoal, ok := plan.goalMap[oldGoal]; ok && newGoal != oldGoal {
				if err := fileio.Rename(src, filepath.Join(dir, newGoal+".pairs.md")); err != nil {
					return err
				}
			}
		}
	}
	revPairs := filepath.Join(dir, "reviewer", "pairs.md")
	if _, err := os.Stat(revPairs); err == nil {
		return rewritePairsFile(revPairs, "", plan)
	}
	return nil
}

func convertSharedLessons(projectDir, homeDir string, plan *migrationPlan) error {
	if strings.TrimSpace(homeDir) == "" {
		return nil
	}
	phys, err := gitops.PhysicalPath(projectDir)
	if err != nil {
		phys = filepath.Clean(projectDir)
	}
	projectKey := fmt.Sprintf("project:%x", sha256.Sum256([]byte(strings.ToLower(phys))))
	for _, rel := range []string{filepath.Join("lessons", "pairs.md"), filepath.Join("lessons", "reviewer", "pairs.md")} {
		path := filepath.Join(homeDir, rel)
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err := rewritePairsFile(path, projectKey+"/", plan); err != nil {
			return err
		}
	}
	return nil
}

func rewritePairsFile(path, blockPrefix string, plan *migrationPlan) error {
	data, err := fileio.ReadFile(path)
	if err != nil {
		return err
	}
	lines := strings.Split(string(data), "\n")
	inTarget := blockPrefix == ""
	changed := false
	for i, rawLine := range lines {
		line, cr := strings.CutSuffix(rawLine, "\r")
		if strings.HasPrefix(line, "## ") {
			heading := strings.TrimPrefix(line, "## ")
			inTarget = blockPrefix == "" || strings.HasPrefix(heading, blockPrefix)
			continue
		}
		if !inTarget || !strings.HasPrefix(line, "- task: ") {
			continue
		}
		rewritten, ok := rewriteLessonTaskLine(line, plan)
		if ok && rewritten != line {
			if cr {
				rewritten += "\r"
			}
			lines[i] = rewritten
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return fileio.WriteFile(path, []byte(strings.Join(lines, "\n")), 0600)
}

func rewriteLessonTaskLine(line string, plan *migrationPlan) (string, bool) {
	body := strings.TrimPrefix(line, "- task: ")
	ref, rest, hasAttempt := strings.Cut(body, " attempt ")
	oldGoal, oldTask, ok := strings.Cut(ref, "/")
	if !ok {
		return line, false
	}
	newGoal, ok1 := plan.goalMap[oldGoal]
	newTask, ok2 := plan.taskMap[taskKey{oldGoal, oldTask}]
	if !ok1 || !ok2 {
		return line, false
	}
	out := "- task: " + newGoal + "/" + newTask
	if hasAttempt {
		out += " attempt " + rest
	}
	return out, true
}

func convertRetroCards(dir string, plan *migrationPlan) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), "R") || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		data, err := fileio.ReadFile(path)
		if err != nil {
			return err
		}
		lines := strings.SplitN(string(data), "\n", 8)
		if len(lines) != 8 || strings.TrimSuffix(lines[6], "\r") != "---" || !strings.HasPrefix(lines[4], "goal:") {
			continue
		}
		line, cr := strings.CutSuffix(lines[4], "\r")
		oldGoal := strings.TrimSpace(strings.TrimPrefix(line, "goal:"))
		newGoal, ok := plan.goalMap[oldGoal]
		if !ok || newGoal == oldGoal {
			continue
		}
		lines[4] = "goal: " + newGoal
		if cr {
			lines[4] += "\r"
		}
		if err := fileio.WriteFile(path, []byte(strings.Join(lines, "\n")), 0600); err != nil {
			return err
		}
	}
	return nil
}

func convertDecisionsDir(dir string, plan *migrationPlan) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		oldGoal := entry.Name()
		newGoal, ok := plan.goalMap[oldGoal]
		if !ok {
			continue
		}
		goalDir := filepath.Join(dir, oldGoal)
		if err := convertDecisionFiles(goalDir, oldGoal, newGoal, plan); err != nil {
			return err
		}
		if newGoal != oldGoal {
			if err := fileio.Rename(goalDir, filepath.Join(dir, newGoal)); err != nil {
				return err
			}
		}
	}
	return nil
}

func convertDecisionFiles(goalDir, oldGoal, newGoal string, plan *migrationPlan) error {
	files, err := os.ReadDir(goalDir)
	if err != nil {
		return err
	}
	for _, f := range files {
		if f.IsDir() {
			continue
		}
		name := f.Name()
		ext := ""
		switch {
		case strings.HasSuffix(name, ".md"):
			ext = ".md"
		case strings.HasSuffix(name, ".lock"):
			ext = ".lock"
		default:
			continue
		}
		oldTask := strings.TrimSuffix(name, ext)
		newTask, ok := plan.taskMap[taskKey{oldGoal, oldTask}]
		if !ok {
			continue
		}
		src := filepath.Join(goalDir, name)
		if ext == ".md" {
			if err := rewriteDecisionHeader(src, oldGoal, oldTask, newGoal, newTask); err != nil {
				return err
			}
		}
		if newTask != oldTask {
			if err := fileio.Rename(src, filepath.Join(goalDir, newTask+ext)); err != nil {
				return err
			}
		}
	}
	return nil
}

func rewriteDecisionHeader(path, oldGoal, oldTask, newGoal, newTask string) error {
	data, err := fileio.ReadFile(path)
	if err != nil {
		return err
	}
	oldPrefix := fmt.Sprintf("Goal: %s / Task: %s / ", oldGoal, oldTask)
	newPrefix := fmt.Sprintf("Goal: %s / Task: %s / ", newGoal, newTask)
	text := string(data)
	if !strings.Contains(text, oldPrefix) {
		return nil
	}
	return fileio.WriteFile(path, []byte(strings.ReplaceAll(text, oldPrefix, newPrefix)), 0600)
}

func convertGoalSubdir(dir string, plan *migrationPlan) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		newGoal, ok := plan.goalMap[entry.Name()]
		if !ok || newGoal == entry.Name() {
			continue
		}
		if err := fileio.Rename(filepath.Join(dir, entry.Name()), filepath.Join(dir, newGoal)); err != nil {
			return err
		}
	}
	return nil
}

func convertEvidenceDir(dir string, plan *migrationPlan) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		oldGoal := entry.Name()
		newGoal, ok := plan.goalMap[oldGoal]
		if !ok {
			continue
		}
		goalDir := filepath.Join(dir, oldGoal)
		if err := rewriteEvidenceReports(goalDir, oldGoal, newGoal); err != nil {
			return err
		}
		if newGoal != oldGoal {
			if err := fileio.Rename(goalDir, filepath.Join(dir, newGoal)); err != nil {
				return err
			}
		}
	}
	return nil
}

func rewriteEvidenceReports(goalDir, oldGoal, newGoal string) error {
	subs, err := os.ReadDir(goalDir)
	if err != nil {
		return err
	}
	oldHeader := "# Landing check: " + oldGoal
	newHeader := "# Landing check: " + newGoal
	for _, sub := range subs {
		if !sub.IsDir() || !strings.HasPrefix(sub.Name(), "check-") {
			continue
		}
		report := filepath.Join(goalDir, sub.Name(), "report.md")
		data, err := fileio.ReadFile(report)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		text := string(data)
		if strings.HasPrefix(text, oldHeader) {
			next := newHeader + text[len(oldHeader):]
			if err := fileio.WriteFile(report, []byte(next), 0644); err != nil {
				return err
			}
		}
	}
	return nil
}

func convertGoalTaskSubdir(dir string, plan *migrationPlan) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		oldGoal := entry.Name()
		newGoal, ok := plan.goalMap[oldGoal]
		if !ok {
			continue
		}
		goalDir := filepath.Join(dir, oldGoal)
		tasks, err := os.ReadDir(goalDir)
		if err != nil {
			return err
		}
		for _, task := range tasks {
			if !task.IsDir() {
				continue
			}
			if newTask, ok := plan.taskMap[taskKey{oldGoal, task.Name()}]; ok && newTask != task.Name() {
				if err := fileio.Rename(filepath.Join(goalDir, task.Name()), filepath.Join(goalDir, newTask)); err != nil {
					return err
				}
			}
		}
		if newGoal != oldGoal {
			if err := fileio.Rename(goalDir, filepath.Join(dir, newGoal)); err != nil {
				return err
			}
		}
	}
	return nil
}

func convertOutputsDir(dir string, plan *migrationPlan) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		mapped, ok := mapAttemptDirName(entry.Name(), plan)
		if !ok || mapped == entry.Name() {
			continue
		}
		if err := fileio.Rename(filepath.Join(dir, entry.Name()), filepath.Join(dir, mapped)); err != nil {
			return err
		}
	}
	return nil
}

func convertSalvageDir(dir string, plan *migrationPlan) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		mapped, ok := mapSalvageFilename(entry.Name(), plan)
		if !ok || mapped == entry.Name() {
			continue
		}
		if err := fileio.Rename(filepath.Join(dir, entry.Name()), filepath.Join(dir, mapped)); err != nil {
			return err
		}
	}
	return nil
}

func convertInboxDismissed(path string, plan *migrationPlan) error {
	data, err := fileio.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var keys []string
	if err := json.Unmarshal(data, &keys); err != nil {
		return fmt.Errorf("decode inbox-dismissed.json: %w", err)
	}
	changed := false
	for i, key := range keys {
		rest, ok := strings.CutPrefix(key, "design-ready:")
		if !ok {
			continue
		}
		chatDraft, rev, ok := strings.Cut(rest, ":r")
		if !ok {
			continue
		}
		chatStr, oldDraft, ok := strings.Cut(chatDraft, "/")
		if !ok {
			continue
		}
		var chatID int64
		if _, err := fmt.Sscanf(chatStr, "%d", &chatID); err != nil || chatID <= 0 {
			continue
		}
		if newDraft, ok := plan.draftMap[draftKey{chatID, oldDraft}]; ok {
			next := fmt.Sprintf("design-ready:%d/%s:r%s", chatID, newDraft, rev)
			if next != key {
				keys[i] = next
				changed = true
			}
		}
	}
	if !changed {
		return nil
	}
	out, err := json.MarshalIndent(keys, "", "  ")
	if err != nil {
		return err
	}
	return fileio.WriteFile(path, append(out, '\n'), 0600)
}
