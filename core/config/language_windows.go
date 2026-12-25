package config

import (
	"errors"
	"os"

	"github.com/almightie0214/igor-theora/core/lang"
)

// FirstLanguage has the console of a new home open in the language of its setup, until the person chooses another.
// Only Windows has a setup.
func FirstLanguage(home string, l lang.Language) error {
	if _, err := os.Stat(consolePath(home)); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return SaveConsole(home, firstConsole(l))
}
