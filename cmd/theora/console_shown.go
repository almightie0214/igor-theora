package main

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/config"
)

func (c *consoleControl) shownModels(data []byte) (consoleRow, int, error) {
	var input struct {
		Revision string   `json:"revision"`
		Shown    []string `json:"shown"`
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	revision, err := config.SaveShownModels(filepath.Join(c.project, ".theora", "config", "theora.json"), input.Shown, input.Revision)
	code := 200
	if err != nil {
		code = 400
	}
	if errors.Is(err, config.ErrConfigChanged) {
		code = 409
	}
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		code = 500
	}
	return consoleRow{"revision": revision}, code, err
}
