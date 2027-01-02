package config

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"

	"github.com/almightie0214/igor-theora/core/fileio"
)

// Companies is what the person settled of the companies that they have accounts of.
type Companies struct {
	// Order has the companies as they are tried. One that is missing comes after them.
	Order []string `json:"order,omitempty"`
	// Main names, for a company, the family of the model that does its work. Only v0.7.0 let a person choose it, and who did
	// keeps it.
	Main map[string]string `json:"main,omitempty"`
}

// Auto is what Theora goes by when it writes the lists of the roles by itself.
type Auto struct {
	Companies
	// Filled has the lists as Theora wrote them, by role. One that is otherwise by now is the person's.
	Filled map[string][]Target `json:"filled,omitempty"`
}

// Wrote tells whether the list of a role is still as Theora wrote it.
func (a Auto) Wrote(role string, list []Target) bool {
	was, wrote := a.Filled[role]
	return wrote && list != nil && slices.EqualFunc(list, was, func(a, b Target) bool { return reflect.DeepEqual(a, b) })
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
