package codex

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"time"
)

var (
	ErrClaudeCredentialsMissing = errors.New("claude_credentials_missing; run claude auth login first")
	ErrXAICredentialsMissing    = errors.New("xai_credentials_missing; run grok login --oauth first")
	ErrClaudeVersionUnknown     = errors.New("claude_version_unknown")
)

// AdoptCLI copies CLI credentials into the current project's own auth file.
// version supplies the output of one claude --version invocation; xai ignores it.
func AdoptCLI(provider, home string, version func() (string, error)) (*Auth, error) {
	if provider != "claude" && provider != "xai" {
		return nil, errors.New("CLI credential adoption requires claude or xai")
	}
	path := filepath.Join(".theora", "config", provider+"-auth.json")
	if err := authAbsent(path); err != nil {
		return nil, err
	}
	var auth *Auth
	var err error
	if provider == "claude" {
		auth, err = adoptClaude(home, version)
	} else {
		auth, err = adoptXAI(home)
	}
	if err != nil {
		return nil, err
	}
	auth.Provider, auth.path = provider, path
	if err := authAbsent(path); err != nil {
		return nil, err
	}
	if err := saveAuth(auth); err != nil {
		return nil, err
	}
	return auth, nil
}

func adoptClaude(home string, version func() (string, error)) (*Auth, error) {
	data, err := os.ReadFile(filepath.Join(home, ".claude", ".credentials.json"))
	if err != nil {
		return nil, ErrClaudeCredentialsMissing
	}
	var source struct {
		OAuth struct {
			Access  string `json:"accessToken"`
			Refresh string `json:"refreshToken"`
			Expires *int64 `json:"expiresAt"`
		} `json:"claudeAiOauth"`
	}
	if json.Unmarshal(data, &source) != nil || source.OAuth.Access == "" || source.OAuth.Refresh == "" || source.OAuth.Expires == nil {
		return nil, ErrClaudeCredentialsMissing
	}
	if version == nil {
		return nil, ErrClaudeVersionUnknown
	}
	output, err := version()
	if err != nil {
		return nil, ErrClaudeVersionUnknown
	}
	v := regexp.MustCompile(`\d+\.\d+\.\d+`).FindString(output)
	if v == "" {
		return nil, ErrClaudeVersionUnknown
	}
	return &Auth{AccessToken: source.OAuth.Access, RefreshToken: source.OAuth.Refresh,
		ExpiresAt: time.UnixMilli(*source.OAuth.Expires).UTC(), UserAgent: fmt.Sprintf("claude-cli/%s (external, cli)", v)}, nil
}

func adoptXAI(home string) (*Auth, error) {
	data, err := os.ReadFile(filepath.Join(home, ".grok", "auth.json"))
	if err != nil {
		return nil, ErrXAICredentialsMissing
	}
	var entries map[string]json.RawMessage
	if json.Unmarshal(data, &entries) != nil {
		return nil, ErrXAICredentialsMissing
	}
	keys := make([]string, 0, len(entries))
	for key := range entries {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var auth *Auth
	var newest time.Time
	for _, key := range keys {
		var entry struct {
			Access  string          `json:"key"`
			Refresh string          `json:"refresh_token"`
			Created string          `json:"create_time"`
			Expires json.RawMessage `json:"expires_at"`
		}
		if json.Unmarshal(entries[key], &entry) != nil || entry.Access == "" || entry.Refresh == "" {
			continue
		}
		created, _ := time.Parse(time.RFC3339, entry.Created)
		if auth != nil && !created.After(newest) {
			continue
		}
		var expiry string
		_ = json.Unmarshal(entry.Expires, &expiry)
		expires, err := time.Parse(time.RFC3339, expiry)
		if err != nil {
			expires = time.Now().UTC()
		}
		auth = &Auth{AccessToken: entry.Access, RefreshToken: entry.Refresh, ExpiresAt: expires}
		newest = created
	}
	if auth == nil {
		return nil, ErrXAICredentialsMissing
	}
	return auth, nil
}
