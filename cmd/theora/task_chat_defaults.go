package main

import "github.com/almightie0214/igor-theora/core/config"

func taskChatDefaults(project string) (model, mode string, err error) {
	defaults, err := designAssistantDefaults(project)
	if err != nil {
		return "", "", err
	}
	// A missing initial model must not discard a person's question.
	model, _, _ = designInitialModel(project)
	return model, defaults.Mode, nil
}

func designAssistantDefaults(project string) (*config.Assistant, error) {
	cfg, err := config.Load(projectConfigPath(project))
	if err != nil {
		return nil, err
	}
	if cfg.Assistant == nil {
		return config.DefaultAssistant(), nil
	}
	return cfg.Assistant, nil
}
