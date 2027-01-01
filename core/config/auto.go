package config

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/fileio"
)

// Auto is what the person settled of the models that Theora picks by itself for the roles that they left open.
type Auto struct {
	// Order has the companies as they are tried. One that is missing comes after them.
	Order []string `json:"order,omitempty"`
	// Main names, for a company, the family of the model that does its work, where the person chose another than Theora.
	Main map[string]string `json:"main,omitempty"`
	// Pass lets the next company answer a conversation once the accounts of the first have used up their limits. What was
	// said then goes to that company too.
	Pass bool `json:"pass,omitempty"`
}

func ReadAuto(home string) (Auto, error) {
	var settings struct {
		Auto Auto `json:"auto"`
	}
	_, err := fileio.ReadJSON(filepath.Join(home, "config", "theora.json"), &settings, false)
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	return settings.Auto, err
}

// ChangeAuto saves what change makes of it. An account may come while the person orders the companies.
func ChangeAuto(home string, change func(*Auto) error) error {
	settingsMu.Lock()
	defer settingsMu.Unlock()
	auto, err := ReadAuto(home)
	if err == nil {
		err = change(&auto)
	}
	if err != nil {
		return err
	}
	return writeSetting(home, "auto", auto)
}

// ReadOlderModels lists the earlier versions that a person turned on beside the latest of each family.
func ReadOlderModels(home string) ([]ModelName, error) {
	var settings struct {
		Models []ModelName `json:"used_models"`
	}
	_, err := fileio.ReadJSON(filepath.Join(home, "config", "theora.json"), &settings, false)
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	return settings.Models, err
}

func SaveOlderModels(home string, models []ModelName) error {
	return saveSetting(home, "used_models", models)
}
