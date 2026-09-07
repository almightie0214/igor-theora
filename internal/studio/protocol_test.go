package studio

import (
	"testing"
)

func TestCatalogFailsClosed(t *testing.T) {
	for _, model := range []string{"mock-model", "gpt-4.1", ""} {
		if _, err := ResolveModel("openai", model, nil); err == nil {
			t.Fatalf("accepted %q", model)
		}
	}
	if _, err := ResolveModel("other", "gpt-4.1-2025-04-14", nil); err == nil {
		t.Fatal("provider accepted")
	}
	if _, err := ResolveModel("openai", "gpt-4.1-2025-04-14", []Capability{"tool_call"}); err == nil {
		t.Fatal("unsupported capability accepted")
	}
	spec, err := ResolveModel("openai", "gpt-4.1-2025-04-14", []Capability{Text})
	if err != nil || spec.ContextTokens != 1047576 || spec.MaxOutputTokens != 32768 {
		t.Fatalf("%+v %v", spec, err)
	}
}
