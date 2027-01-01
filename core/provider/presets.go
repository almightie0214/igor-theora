package provider

import (
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/claude"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
)

// A registry belongs to one home, never to the process or the user profile.
type Registry []codex.Provider

func Providers(home string) (Registry, error) {
	settings, err := config.ReadProviders(home)
	if err != nil {
		return nil, err
	}
	return WithCustom(settings.Custom), nil
}

// WithCustom are the providers that Theora knows and these of the person.
func WithCustom(custom []config.CustomProvider) Registry {
	list := Registry(slices.Clone(codex.Providers))
	for _, c := range custom {
		_, name, _ := strings.Cut(c.ID, ":") // as the person wrote it
		p := codex.Provider{ID: c.ID, Name: name, Key: c.Command == "", Command: c.Command, Args: c.Args, Format: c.Format, BaseURL: strings.TrimRight(c.BaseURL, "/")}
		if c.ContextWindow > 0 {
			p.Windows = map[string]int{"": c.ContextWindow}
		}
		switch c.Format {
		case "messages":
			p.KeyHeader = "x-api-key"
		case "gemini":
			p.KeyHeader = "x-goog-api-key"
		}
		list = append(list, p)
	}
	return list
}

func (list Registry) Find(id string) (codex.Provider, bool) {
	for _, p := range list {
		if p.ID == id {
			return p, true
		}
	}
	return codex.Provider{}, false
}

func options(p codex.Provider) codex.Options {
	if p.Format != "" {
		return atAddress(p.Format, p.BaseURL)
	}
	return builtinOptions(p.ID)
}

// atAddress are the options of a format at an address, with what the service there does in its own way.
func atAddress(format, base string) (opts codex.Options) {
	switch format {
	case "responses":
		opts = codex.OpenAIOptions()
		opts.URL, opts.ModelsURL = base+"/responses", base+"/models"
	case "chat_completions":
		opts = codex.ChatOptions(base)
	case "messages":
		opts = claude.Options(base)
	case "gemini":
		opts = codex.GeminiOptions(base)
	}
	return opts.AtAddress(base, format)
}

func builtinOptions(id string) codex.Options {
	switch id {
	case "codex":
		return codex.CodexOptions()
	case "openai":
		return codex.OpenAIOptions()
	case "claude":
		return claude.SubscriptionOptions()
	case "anthropic":
		return claude.Options("https://api.anthropic.com/v1")
	case "xai":
		return codex.XAIOptions()
	case "gemini":
		return codex.GeminiOptions("https://generativelanguage.googleapis.com/v1beta")
	case "meta":
		return atAddress("responses", "https://api.meta.ai/v1")
	case "coral":
		return atAddress("responses", "https://inference.coralbricks.ai/v1")
	case "hive":
		return atAddress("chat_completions", "https://api-cdn.thehive.ai/api/v3")
	case "tokenharbor":
		return atAddress("responses", "https://tokenharbor.ai/v1")
	case "vertex":
		return codex.VertexOptions()
	case "typesafe":
		return codex.Options{URL: "https://api.typesafe.ai/v1/systemone"}
	case "google":
		return codex.Options{URL: "https://generativelanguage.googleapis.com/v1beta/decisions"}
	}
	panic("provider without API settings")
}
