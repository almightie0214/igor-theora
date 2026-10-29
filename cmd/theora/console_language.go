package main

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
)

func consoleLanguageWriteRoutes() []consoleRoute {
	return []consoleRoute{consolePostRoute("/settings/language", true, false, consoleRouteBody{media: "application/json", limit: 64 * 1024},
		func(c *consoleControl, _ context.Context, _ string, data []byte, target consoleTarget) (consoleRow, int, error) {
			return c.language(data, target)
		})}
}

func (c *consoleControl) language(data []byte, target consoleTarget) (consoleRow, int, error) {
	var input struct {
		Language string `json:"language"`
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	valid := false
	for _, language := range lang.Languages() {
		valid = valid || input.Language == language.Code
	}
	if !valid {
		return nil, 400, errors.New("invalid language")
	}
	home, err := config.HomeDir()
	if err != nil {
		return nil, 500, err
	}
	if err := lang.Save(filepath.Dir(home), input.Language); err != nil {
		return nil, 500, err
	}
	root, err := engineRoot()
	if err != nil {
		return nil, 500, err
	}
	c.wakeEngine(root, "")
	return consoleRow{"language": input.Language}, 200, nil
}
