package main

func taskChatDefaults(project string) (string, error) {
	// A missing initial model must not discard a person's question.
	model, _, _ := designInitialModel(project)
	return model, nil
}
