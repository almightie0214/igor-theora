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
		p := codex.Provider{ID: c.ID, Name: c.ID, Key: c.Command == "", Command: c.Command, Args: c.Args, Format: c.Format, BaseURL: strings.TrimRight(c.BaseURL, "/")}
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
	switch p.Format {
	case "responses":
		opts := codex.OpenAIOptions()
		opts.URL, opts.ModelsURL = p.BaseURL+"/responses", p.BaseURL+"/models"
		return opts
	case "chat_completions":
		return codex.ChatOptions(p.BaseURL)
	case "messages":
		return claude.Options(p.BaseURL)
	case "gemini":
		return codex.GeminiOptions(p.BaseURL)
	}
	return builtinOptions(p.ID)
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
	case "coral":
		return codex.CoralOptions()
	case "hive":
		return codex.HiveOptions()
	case "tokenharbor":
		return codex.TokenHarborOptions()
	case "vertex":
		return codex.VertexOptions()
	case "typesafe":
		return codex.Options{URL: "https://api.typesafe.ai/v1/systemone"}
	case "google":
		return codex.Options{URL: "https://generativelanguage.googleapis.com/v1beta/decisions"}
	}
	panic("provider without API settings")
}
