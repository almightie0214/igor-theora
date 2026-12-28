package config

import (
	"slices"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

// readLanguage reads the choice even if another setting is invalid.
func readLanguage(home string) lang.Language {
	var console struct {
		Language lang.Language `json:"language"`
	}
	// The console shows the person a file that cannot be read.
	if _, err := fileio.ReadJSON(consolePath(home), &console, false); err == nil && slices.Contains(lang.Languages(), console.Language) {
		return console.Language
	}
	return lang.Korean
}

// CurrentLanguage reads the startup choice, including for commands that need no home.
func CurrentLanguage() lang.Language {
	home, err := HomeDir()
	if err != nil {
		return lang.Korean
	}
	return readLanguage(home)
}

func languages() []string {
	var ids []string
	for _, l := range lang.Languages() {
		ids = append(ids, string(l))
	}
	return ids
}
