package lang

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
)

func Read(home string) string {
	path := filepath.Join(home, "config", "language.json")
	var value struct {
		Language string `json:"language"`
	}
	_, err := fileio.ReadJSON(path, &value, false)
	if os.IsNotExist(err) {
		return "ko"
	}
	if err == nil && !valid(value.Language) {
		err = fmt.Errorf("%s: unknown language %q", path, value.Language)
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
