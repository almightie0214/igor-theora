package main

import "github.com/almightie0214/igor-theora/core/config"

func taskChatDefaults(project string) (model, mode string, err error) {
	cfg, err := config.Load(projectConfigPath(project))
	if err != nil {
		return "", "", err
	}
	defaults := cfg.Assistant
	if defaults == nil {
		defaults = config.DefaultAssistant()
	}
	// A missing initial model must not discard a person's question.
	model, _, _ = designInitialModel(project)
	return model, defaults.Mode, nil
}
