package codex

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

type Provider struct {
	ID, Name string
	// Company groups providers that sign in to the same company's accounts. Their accounts
	// share one order, and a model any of them offers is tried on all of them in that order.
	Company string
	// CompanyModels marks a provider that takes any model ID of its company, as Claude Code's --model does.
	CompanyModels  bool
	Command        string
	Args           []string
	Key            bool
	ServiceAccount bool
	KeyOnly        bool
	JudgeOnly      bool
	// Fixed catalog for a provider without a discovery endpoint; Claude Code's are aliases it resolves.
	Models          []string
	BaseURL, Format string
	KeyHeader       string // Empty means Authorization: Bearer.
	// ByAddress marks a service that a new account reaches as a custom API. Accounts registered under its name here go on.
	ByAddress bool
	// Windows are the context sizes of the models whose list tells none, by the family in the name of a model: gpt-astra of
	// gpt-6.3-astra. The one without a family is for every model.
	Windows map[string]int
}

// Group names the account order the provider's accounts belong to: its company, or the provider alone.
func (p Provider) Group() string {
	if p.Company != "" {
		return p.Company
	}
	return p.ID
}

// Companies are the display names of the provider companies.
var Companies = map[string]string{"anthropic": "Anthropic", "openai": "OpenAI", "google": "Google", "xai": "xAI", "meta": "Meta"}

// GroupOf is the account order of a provider ID; an ID that is not built in orders alone.
func GroupOf(id string) string {
	if p, ok := ProviderByID(id); ok {
		return p.Group()
	}
	return id
}

// GroupMembers are the built-in providers in a company, or nil for a provider that orders alone.
func GroupMembers(group string) []Provider {
	var members []Provider
	for _, p := range Providers {
		if p.Company != "" && p.Company == group {
			members = append(members, p)
		}
	}
	return members
}

func (p Provider) Transport() string {
	if p.Command != "" {
		return "cli"
	}
	return "direct"
}

func IsCLI(id string) bool {
	p, _ := ProviderByID(id)
	return p.Command != "" || strings.HasPrefix(id, "acp:")
}

// BySubscription tells whether a subscription pays for the provider's calls: one that Theora signs in to itself, or that
// of an official CLI. An agent that a person wrote down signs in on its own, so what pays for it is not known.
func (p Provider) BySubscription() bool {
	return IsSubscription(p.ID) || p.Command != "" && !strings.HasPrefix(p.ID, "acp:")
}

func (p Provider) MultiAccount() bool {
	return p.Command == "" || p.ID == "claude-cli" || p.ID == "codex-cli"
}

func (p Provider) SupportsServiceTier() bool {
	return p.ID == "codex" || p.ID == "openai" || p.ID == "codex-cli"
}

func (p Provider) Isolation() string {
	if p.Command != "" && p.ID != "claude-cli" && p.ID != "codex-cli" {
		return "agent"
	}
	return "theora-srt"
}

// Held requires every tool call to go through Theora. A CLI must refuse to start a turn if it cannot enforce this.
func (p Provider) Held() bool { return p.Isolation() == "theora-srt" }

// IsHeld is Held by the ID of a provider.
func IsHeld(id string) bool {
	p, _ := ProviderByID(id)
	return p.Held() && !strings.HasPrefix(id, "acp:")
}

// EndpointKey binds credentials and conversations to a custom provider's actual
// destination. Built-in providers have a fixed destination per ID.
func (p Provider) EndpointKey() string {
	if strings.HasPrefix(p.ID, "acp:") {
		sum := sha256.Sum256([]byte("acp\x00" + strings.Join(append([]string{p.Command}, p.Args...), "\x00")))
		return hex.EncodeToString(sum[:])
	}
	if p.Format == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(p.Format + "\x00" + p.BaseURL))
	return hex.EncodeToString(sum[:])
}

// CatalogKey scopes model lists, measurements and lookups to one provider definition.
func (p Provider) CatalogKey() string {
	if endpoint := p.EndpointKey(); endpoint != "" {
		return p.ID + "@" + endpoint
	}
	return p.ID
}

// Providers are those that Theora knows by name. The lists of OpenAI, Meta and Vertex AI tell no context size and have models
// of pictures and sound too, so the families that write have theirs here, as the documents of each company give it.
var Providers = []Provider{
	{ID: "codex-cli", Name: "Codex CLI", Company: "openai", Command: "codex", Args: []string{"app-server", "--stdio"}},
	{ID: "claude-cli", Name: "Claude Code", Company: "anthropic", CompanyModels: true, Command: "claude", Models: []string{"sonnet", "opus", "haiku"}},
	{ID: "agy", Name: "Antigravity CLI", Company: "google", Command: "agy", Args: []string{"acp", "--disable-telemetry", "--include-default-customizations=false"}},
	{ID: "grok-cli", Name: "Grok CLI", Company: "xai", Command: "grok", Args: []string{"--disallowed-tools", "shell,read,edit,grep,glob,ls,task", "agent", "--no-leader", "stdio"}},
	{ID: "muse-cli", Name: "Muse Code", Company: "meta", Command: "muse", Args: []string{"acp"}},
	{ID: "codex", Name: "ChatGPT (codex)", Company: "openai"},
	{ID: "openai", Name: "OpenAI", Company: "openai", Key: true, KeyOnly: true, Windows: map[string]int{"gpt-astra": 922_000, "gpt-sol": 922_000, "gpt-terra": 922_000, "gpt-luna": 922_000}},
	{ID: "claude", Name: "Claude", Company: "anthropic"},
	{ID: "anthropic", Name: "Anthropic", Company: "anthropic", Key: true, KeyOnly: true, KeyHeader: "x-api-key"},
	{ID: "xai", Name: "xAI", Company: "xai", Key: true, KeyOnly: true},
	{ID: "gemini", Name: "Gemini", Company: "google", Key: true, KeyOnly: true, KeyHeader: "x-goog-api-key"},
	{ID: "meta", Name: "Meta", Company: "meta", Key: true, KeyOnly: true, Windows: map[string]int{"muse-wonder": 1 << 20, "muse-spark": 1 << 20, "muse-ember": 1 << 20}},
	{ID: "coral", Name: "Coral", Key: true, KeyOnly: true, ByAddress: true},
	{ID: "hive", Name: "Hive", Key: true, KeyOnly: true, ByAddress: true},
	{ID: "tokenharbor", Name: "Token Harbor", Key: true, KeyOnly: true, ByAddress: true},
	{ID: "vertex", Name: "Vertex AI", Company: "google", Key: true, KeyOnly: true, ServiceAccount: true,
		Windows: map[string]int{"gemini-neon": 1 << 20, "gemini-carbon": 1 << 20, "gemini-hydrogen": 1 << 20, "gemini-helium": 1 << 20}},
	{ID: "typesafe", Name: "TypeSafe (Jev)", Key: true, KeyOnly: true, JudgeOnly: true, Models: []string{"jev-preview", "jev-latest"}},
	{ID: "google", Name: "Google (Gemini decision)", Company: "google", Key: true, KeyOnly: true, JudgeOnly: true, Models: []string{"gemini-decision-1"}, KeyHeader: "x-goog-api-key"},
}

func ProviderByID(id string) (Provider, bool) {
	for _, provider := range Providers {
		if provider.ID == id {
			return provider, true
		}
	}
	return Provider{}, false
}
