package main

import "github.com/almightie0214/igor-theora/core/config"

func consoleRetrieval(settings *config.Retrieval) config.Retrieval {
	if settings == nil {
		return config.Retrieval{Method: "decision"}
	}
	return *settings
}

func (c *consoleControl) retrievalSave(data []byte, target consoleTarget) (consoleRow, int, error) {
	var input struct {
		config.Retrieval
		Revision string `json:"revision"`
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	revision, changed, err := config.SaveRetrieval(settingsPath(), input.Retrieval, input.Revision)
	return c.judgeSaved(target, input.Revision, revision, changed, err)
}
