package lang

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
)

func Read(home string) string {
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
	if err == nil && !valid(value.Language) {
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
