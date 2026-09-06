package studio

import "fmt"

// Capability describes an implemented adapter capability, not every provider feature.
type Capability string

const Text Capability = "text"

// ModelSpec pins a provider snapshot and its documented token limits.
type ModelSpec struct {
	Provider         string
	Model            string
	ProtocolRevision string
	ContextTokens    int
	MaxOutputTokens  int
}

// ResolveModel fails closed: aliases and unimplemented features are not routes.
func ResolveModel(provider, model string, required []Capability) (ModelSpec, error) {
	if provider != "openai" || model != "gpt-4.1-2025-04-14" {
		return ModelSpec{}, fmt.Errorf("unsupported provider/model")
	}
	for _, capability := range required {
		if capability != Text {
			return ModelSpec{}, fmt.Errorf("unsupported adapter capability")
		}
	}
	return ModelSpec{provider, model, "openai-chat-text-v1", 1047576, 32768}, nil
}
