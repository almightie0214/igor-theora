package config

import (
	"errors"
	"log/slog"
	"os"
	"slices"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

// Language is the one the person reads. It is Korean until chosen, and while the setting cannot be read. What else is wrong
// with the console settings does not matter to it.
func Language(home string) lang.Language {
	var console struct {
		Language lang.Language `json:"language"`
	}
	_, err := fileio.ReadJSON(consolePath(home), &console, false)
	if err == nil && slices.Contains(lang.Languages(), console.Language) {
		return console.Language
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		slog.Warn("invalid language setting", "path", consolePath(home), "error", err)
	}
	return lang.Korean
}

// CurrentLanguage is for a program that has no home at hand.
func CurrentLanguage() lang.Language {
	home, err := HomeDir()
	if err != nil {
		return lang.Korean
	}
	return Language(home)
}

func languages() []string {
	var ids []string
	for _, l := range lang.Languages() {
		ids = append(ids, string(l))
	}
	return ids
}

// FirstLanguage has the console of a new home open in the language of its setup, until the person chooses another.
func FirstLanguage(home string, l lang.Language) error {
	if _, err := os.Stat(consolePath(home)); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return SaveConsole(home, firstConsole(l))
}
