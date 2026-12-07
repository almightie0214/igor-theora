package lang

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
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
	path := filepath.Join(home, "config", "language.json")
	data, err := fileio.ReadFile(path)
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
	home, err := config.HomeDir()
	if err != nil {
		slog.Warn("language home unavailable", "error", err)
		return "ko"
	}
	return Read(home)
}
