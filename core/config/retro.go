package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"
)

type Retro struct {
	Every string `json:"every"`
	At    string `json:"at"`
}

func (r Retro) Validate() error {
	switch r.Every {
	case "off", "12h", "1d", "3d", "7d":
	default:
		return fmt.Errorf("retro.every must be off, 12h, 1d, 3d or 7d")
	}
	if len(r.At) != 5 {
		return fmt.Errorf("retro.at must be HH:MM")
	}
	if _, err := time.Parse("15:04", r.At); err != nil {
		return fmt.Errorf("retro.at must be HH:MM: %w", err)
	}
	return nil
}

// SaveRetro replaces only the schedule, sharing the config write lock and revision.
func SaveRetro(path string, retro Retro, revision string) (string, error) {
	rolesMu.Lock()
	defer rolesMu.Unlock()
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if rolesRevision(data) != revision {
		return "", ErrConfigChanged
	}
	if err := retro.Validate(); err != nil {
		return "", err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return "", err
	}
	if fields == nil {
		return "", errors.New("config must be an object")
	}
	fields["retro"], err = json.Marshal(retro)
	if err != nil {
		return "", err
	}
	return writeConfig(path, rawConfig(fields))
}
