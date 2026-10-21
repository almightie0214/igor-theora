package config

import (
	"encoding/json"
	"fmt"
	"os"
)

// SaveLimits changes only max_parallel_tasks, sharing the config writers' lock.
func SaveLimits(path string, maxParallel int) error {
	if maxParallel < 1 || maxParallel > 16 {
		return fmt.Errorf("max_parallel_tasks must be an integer from 1 to 16")
	}
	return saveKey(path, "limits", "max_parallel_tasks", json.RawMessage(fmt.Sprint(maxParallel)))
}

// SaveCache changes only cache.claude_ttl the same way (§11.6).
func SaveCache(path, ttl string) error {
	if ttl != "5m" && ttl != "1h" {
		return fmt.Errorf("claude_ttl must be 5m or 1h")
	}
	return saveKey(path, "cache", "claude_ttl", json.RawMessage(fmt.Sprintf("%q", ttl)))
}

// saveKey replaces one key inside a top-level object and writes the whole file
// under the config writers' lock, keeping every other known key's bytes.
func saveKey(path, object, key string, value json.RawMessage) error {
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
	values[key] = value
	fields[object] = rawConfig(values)
	_, err = writeConfig(path, rawConfig(fields))
	return err
}
