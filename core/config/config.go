package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"
)

func HomeDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("locate Theora home: %w", err)
	}
	return filepath.Join(home, ".theora"), nil
}

func SecretsIn(home string) string {
	return filepath.Join(home, "secrets")
}

func SecretsDir() (string, error) {
	home, err := HomeDir()
	if err != nil {
		return "", err
	}
	return SecretsIn(home), nil
}

func NoProgressLimit(home string, fallback time.Duration) (time.Duration, error) {
	var settings struct {
		Minutes *int64 `json:"no_progress_minutes"`
	}
	data, err := os.ReadFile(filepath.Join(home, "config", "theora.json"))
	if errors.Is(err, os.ErrNotExist) {
		return fallback, nil
	}
	if err != nil {
		return 0, err
	}
	if err = json.Unmarshal(data, &settings); err != nil {
		return 0, err
	}
	if settings.Minutes == nil || *settings.Minutes == 0 {
		return fallback, nil
	}
	n := *settings.Minutes
	if n < 0 || n > math.MaxInt64/int64(time.Minute) {
		return 0, errors.New("no_progress_minutes must be a nonnegative duration in minutes")
	}
	return time.Duration(n) * time.Minute, nil
}
