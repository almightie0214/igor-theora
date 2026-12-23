package config

import (
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

type languageFile struct {
	Language lang.Language `json:"language"`
}

func languagePath(home string) string { return filepath.Join(home, "config", "language.json") }

// Language is the one the person reads. It is Korean until chosen, and while the setting cannot be read.
func Language(home string) lang.Language {
	var file languageFile
	_, err := fileio.ReadJSON(languagePath(home), &file, false)
	if err == nil {
		err = checkLanguage(file.Language)
	}
	if err == nil {
		return file.Language
	}
	if !errors.Is(err, os.ErrNotExist) {
		slog.Warn("invalid language setting", "path", languagePath(home), "error", err)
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

func checkLanguage(l lang.Language) error {
	if !slices.Contains(lang.Languages(), l) {
		return lang.Errorf("알 수 없는 언어: %q", l)
	}
	return nil
}

func SaveLanguage(home string, l lang.Language) error {
	if err := checkLanguage(l); err != nil {
		return err
	}
	if err := fileio.EnsurePrivateDirectory(filepath.Dir(languagePath(home))); err != nil {
		return err
	}
	data, err := json.Marshal(languageFile{l})
	if err != nil {
		return err
	}
	return fileio.WriteFile(languagePath(home), data, 0600)
}
