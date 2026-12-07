package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func HomeDir() (string, error) {
	if home, ok := os.LookupEnv("THEORA_HOME"); ok {
		if !filepath.IsAbs(home) {
			return "", fmt.Errorf("THEORA_HOME must be absolute: %q", home)
		}
		return filepath.Clean(home), nil
	}
	exe, err := os.Executable()
	if err == nil && strings.EqualFold(filepath.Base(filepath.Dir(exe)), "bin") {
		return filepath.Dir(filepath.Dir(exe)), nil
	}
	return "", errors.New("set THEORA_HOME or place the executable in <home>\\bin\\")
}

func SecretsDir() (string, error) {
	profile, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(profile) {
		return "", fmt.Errorf("user profile must be absolute: %q", profile)
	}
	return filepath.Join(profile, ".theora", "secrets"), nil
}

const DefaultCompact = 80

type settings struct {
	Minutes *int64 `json:"no_progress_minutes"`
	Compact *int   `json:"compaction_percent"`
}

func readSettings(home string) (settings, error) {
	var s settings
	data, err := os.ReadFile(filepath.Join(home, "config", "theora.json"))
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err == nil {
		err = json.Unmarshal(data, &s)
	}
	return s, err
}

func CompactionPercent(home string) (int, error) {
	settings, err := readSettings(home)
	if err != nil {
		return 0, err
	}
	if settings.Compact == nil {
		return DefaultCompact, nil
	}
	if *settings.Compact < 1 || *settings.Compact > 100 {
		return 0, errors.New("compaction_percent must be between 1 and 100")
	}
	return *settings.Compact, nil
}

func NoProgressLimit(home string, fallback time.Duration) (time.Duration, error) {
	settings, err := readSettings(home)
	if err != nil {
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
