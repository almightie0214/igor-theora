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
	Reasoning        bool
}

// ResolveModel fails closed: aliases and unimplemented features are not routes.
func ResolveModel(provider, model string, required []Capability) (ModelSpec, error) {
	if provider != "openai" {
		return ModelSpec{}, fmt.Errorf("unsupported provider/model")
	}
	for _, capability := range required {
		if capability != Text {
			return ModelSpec{}, fmt.Errorf("unsupported adapter capability")
		}
	}
	switch model {
	case "gpt-4.1-2025-04-14":
		return ModelSpec{provider, model, "openai-chat-text-v2", 1047576, 32768, false}, nil
	case "gpt-5-mini-2025-08-07":
		return ModelSpec{provider, model, "openai-chat-reasoning-text-v1", 400000, 128000, true}, nil
	default:
		return ModelSpec{}, fmt.Errorf("unsupported provider/model")
	}
}
