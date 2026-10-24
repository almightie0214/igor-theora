package lang

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
)

func valid(fsys fs.FS, code string) bool {
	for _, language := range languages(fsys) {
		if language.Code == code {
			return true
		}
	}
	return false
}

func Read(home string) string { return read(home, tables) }

func read(home string, fsys fs.FS) string {
	path := filepath.Join(home, ".theora", "language.json")
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return "ko"
	}
	var value struct {
		Language string `json:"language"`
	}
	if err == nil {
		err = json.Unmarshal(data, &value)
	}
	if err == nil && !valid(fsys, value.Language) {
		err = fmt.Errorf("unknown language %q", value.Language)
	}
	if err != nil {
		slog.Warn("invalid language setting", "path", path, "error", err)
		return "ko"
	}
	return value.Language
}

func Current() string {
	home, err := os.UserHomeDir()
	if err != nil {
		slog.Warn("language home unavailable", "error", err)
		return "ko"
	}
	return Read(home)
}

func Save(home, code string) error {
	if !valid(tables, code) {
		return fmt.Errorf("unknown language %q", code)
	}
	dir := filepath.Join(home, ".theora")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create language directory: %w", err)
	}
	file, err := os.CreateTemp(dir, "language-*.json")
	if err != nil {
		return fmt.Errorf("create language file: %w", err)
	}
	defer os.Remove(file.Name())
	_, writeErr := fmt.Fprintf(file, "{\"language\":%q}\n", code)
	closeErr := file.Close()
	if writeErr != nil {
		return fmt.Errorf("write language file: %w", writeErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close language file: %w", closeErr)
	}
	if err := os.Rename(file.Name(), filepath.Join(dir, "language.json")); err != nil {
		return fmt.Errorf("publish language file: %w", err)
	}
	return nil
}
