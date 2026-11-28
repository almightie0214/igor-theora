package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
)

// assetTransaction records every file write and path rename so a failure in any
// later migration step can restore every disk asset in strict reverse order.
type assetTransaction struct {
	undo []func() error
}

func (tx *assetTransaction) rename(oldPath, newPath string) error {
	if err := fileio.Rename(oldPath, newPath); err != nil {
		return err
	}
	tx.undo = append(tx.undo, func() error {
		return fileio.Rename(newPath, oldPath)
	})
	return nil
}

func (tx *assetTransaction) writeFile(path string, data []byte, mode os.FileMode) error {
	orig, err := fileio.ReadFile(path)
	if err != nil {
		return err
	}
	origMode := mode
	if info, statErr := os.Stat(path); statErr == nil {
		origMode = info.Mode().Perm()
	}
	if err := fileio.WriteFile(path, data, mode); err != nil {
		return err
	}
	tx.undo = append(tx.undo, func() error {
		return fileio.WriteFile(path, orig, origMode)
	})
	return nil
}

func (tx *assetTransaction) rollback() error {
	if tx == nil {
		return nil
	}
	var err error
	for i := len(tx.undo) - 1; i >= 0; i-- {
		err = errors.Join(err, tx.undo[i]())
	}
	tx.undo = nil
	return err
}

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
