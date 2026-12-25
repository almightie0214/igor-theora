package config

import (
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
	// The console shows the person a file that cannot be read.
	if _, err := fileio.ReadJSON(consolePath(home), &console, false); err == nil && slices.Contains(lang.Languages(), console.Language) {
		return console.Language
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
