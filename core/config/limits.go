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
	limits := map[string]json.RawMessage{}
	if raw, ok := fields["limits"]; ok {
		if err := json.Unmarshal(raw, &limits); err != nil {
			return err
		}
		if limits == nil {
			return fmt.Errorf("limits must be an object")
		}
	}
	limits["max_parallel_tasks"] = json.RawMessage(fmt.Sprint(maxParallel))
	fields["limits"] = rawConfig(limits)
	_, err = writeConfig(path, rawConfig(fields))
	return err
}
