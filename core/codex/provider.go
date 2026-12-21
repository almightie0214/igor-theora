package codex

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

type Provider struct {
	ID, Name        string
	Command         string
	Args            []string
	Key             bool
	ServiceAccount  bool
	KeyOnly         bool
	JudgeOnly       bool
	Models          []string // Fixed catalog for a provider without a discovery endpoint.
	BaseURL, Format string
	KeyHeader       string // Empty means Authorization: Bearer.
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

func (p Provider) MultiAccount() bool {
	return p.Command == "" || p.ID == "claude-cli" || p.ID == "codex-cli"
}

func (p Provider) SupportsServiceTier() bool {
	return p.ID == "codex" || p.ID == "openai" || p.ID == "codex-cli"
}

func (p Provider) Isolation() string {
	if p.Command != "" && p.ID != "claude-cli" {
		return "agent"
	}
	return "theora-srt"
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

var Providers = []Provider{
	{ID: "codex-cli", Name: "Codex", Command: "codex", Args: []string{"app-server", "--stdio"}},
	{ID: "claude-cli", Name: "Claude Code", Command: "claude", Models: []string{"sonnet", "opus", "haiku"}},
	{ID: "agy", Name: "Antigravity", Command: "agy", Args: []string{"acp", "--disable-telemetry"}},
	{ID: "grok-cli", Name: "Grok CLI", Command: "grok", Args: []string{"agent", "--no-leader", "stdio"}},
	{ID: "codex", Name: "ChatGPT (codex)"},
	{ID: "openai", Name: "OpenAI", Key: true, KeyOnly: true},
	{ID: "anthropic", Name: "Anthropic", Key: true, KeyOnly: true, KeyHeader: "x-api-key"},
	{ID: "xai", Name: "xAI", Key: true, KeyOnly: true},
	{ID: "gemini", Name: "Gemini", Key: true, KeyOnly: true, KeyHeader: "x-goog-api-key"},
	{ID: "coral", Name: "Coral", Key: true, KeyOnly: true},
	{ID: "hive", Name: "Hive", Key: true, KeyOnly: true},
	{ID: "tokenharbor", Name: "Token Harbor", Key: true, KeyOnly: true},
	{ID: "vertex", Name: "Vertex AI", Key: true, KeyOnly: true, ServiceAccount: true},
	{ID: "typesafe", Name: "TypeSafe (Jev)", Key: true, KeyOnly: true, JudgeOnly: true, Models: []string{"jev-preview", "jev-latest"}},
	{ID: "google", Name: "Google (Gemini decision)", Key: true, KeyOnly: true, JudgeOnly: true, Models: []string{"gemini-decision-1"}, KeyHeader: "x-goog-api-key"},
}

func ProviderByID(id string) (Provider, bool) {
	for _, provider := range Providers {
		if provider.ID == id {
			return provider, true
		}
	}
	return Provider{}, false
}
