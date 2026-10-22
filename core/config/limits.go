package config

import (
	"encoding/json"
	"fmt"
	"os"
)

func SaveLimits(path string, maxParallel, compactionPercent int) error {
	if maxParallel < 1 || maxParallel > 16 {
		return fmt.Errorf("max_parallel_tasks must be an integer from 1 to 16")
	}
	if err := validateCompactionPercent(compactionPercent); err != nil {
		return err
	}
	return saveKeys(path, "limits", map[string]json.RawMessage{
		"max_parallel_tasks": json.RawMessage(fmt.Sprint(maxParallel)),
		"compaction_percent": json.RawMessage(fmt.Sprint(compactionPercent)),
	})
}

func validateCompactionPercent(percent int) error {
	if percent < 50 || percent > 95 {
		return fmt.Errorf("limits.compaction_percent must be an integer from 50 to 95")
	}
	return nil
}

func SaveCache(path, ttl string) error {
	if ttl != "5m" && ttl != "1h" {
		return fmt.Errorf("claude_ttl must be 5m or 1h")
	}
	return saveKeys(path, "cache", map[string]json.RawMessage{"claude_ttl": json.RawMessage(fmt.Sprintf("%q", ttl))})
}

func saveKeys(path, object string, changes map[string]json.RawMessage) error {
	rolesMu.Lock()
	defer rolesMu.Unlock()
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	if fields == nil {
		return fmt.Errorf("config must be an object")
	}
	values := map[string]json.RawMessage{}
	if raw, ok := fields[object]; ok {
		if err := json.Unmarshal(raw, &values); err != nil {
			return err
		}
		if values == nil {
			return fmt.Errorf("%s must be an object", object)
		}
	}
	for key, value := range changes {
		values[key] = value
	}
	fields[object] = rawConfig(values)
	_, err = writeConfig(path, rawConfig(fields))
	return err
}
