package config

import (
	"encoding/json"
	"fmt"
	"time"
)

func SaveLimits(path string, maxParallel, compactionPercent int, idle, humanWait string, maxFixRounds *int, revision *string) error {
	if maxParallel < 1 || maxParallel > 16 {
		return fmt.Errorf("max_parallel_tasks must be an integer from 1 to 16")
	}
	if err := validateCompactionPercent(compactionPercent); err != nil {
		return err
	}
	duration, err := time.ParseDuration(idle)
	if err != nil || duration <= 0 {
		return fmt.Errorf("tools.run_idle_timeout must be a positive duration")
	}
	duration, err = time.ParseDuration(humanWait)
	if err != nil || duration <= 0 {
		return fmt.Errorf("limits.human_wait must be a positive duration")
	}
	wait, err := json.Marshal(humanWait)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(idle)
	if err != nil {
		return err
	}
	changes := map[string]map[string]json.RawMessage{
		"limits": {
			"max_parallel_tasks": json.RawMessage(fmt.Sprint(maxParallel)),
			"compaction_percent": json.RawMessage(fmt.Sprint(compactionPercent)),
			"human_wait":         wait,
		},
		"tools": {"run_idle_timeout": raw},
	}
	if maxFixRounds != nil {
		if *maxFixRounds < 1 {
			return fmt.Errorf("limits.max_fix_rounds must be a positive integer")
		}
		changes["limits"]["max_fix_rounds"] = json.RawMessage(fmt.Sprint(*maxFixRounds))
	}
	return saveKeys(path, changes, revision)
}

func validateCompactionPercent(percent int) error {
	if percent < 50 || percent > 95 {
		return fmt.Errorf("limits.compaction_percent must be an integer from 50 to 95")
	}
	return nil
}

func SaveChatMinutes(path string, minutes int, revision *string) error {
	if err := (Cache{ChatMinutes: minutes}).validate(); err != nil {
		return err
	}
	return saveKeys(path, map[string]map[string]json.RawMessage{"cache": {"chat_minutes": json.RawMessage(fmt.Sprint(minutes))}}, revision)
}

func saveKeys(path string, changes map[string]map[string]json.RawMessage, revision *string) error {
	rolesMu.Lock()
	defer rolesMu.Unlock()
	data, err := readConfigBytes(path)
	if err != nil {
		return err
	}
	if revision != nil && rolesRevision(data) != *revision {
		return ErrConfigChanged
	}
	fields, err := configFields(data)
	if err != nil {
		return err
	}
	for object, members := range changes {
		fields[object], err = replaceConfigMembers(fields[object], members)
		if err != nil {
			return fmt.Errorf("%s: %w", object, err)
		}
	}
	next, err := writeConfig(path, rawConfig(fields))
	if err == nil && revision != nil {
		*revision = next
	}
	return err
}
