package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
)

// Claude and xAI tokens omit email and plan, so those come from the profile endpoint (§8.5).
type profileURLs struct{ claude, xai string }

var accountProfileURLs = profileURLs{
	claude: "https://api.anthropic.com/api/oauth/profile",
	xai:    "https://cli-chat-proxy.grok.com/v1/user?include=subscription",
}

var profileClient = &http.Client{Timeout: 10 * time.Second}

// One refresh at a time: concurrent settings reads would ask twice and race on the cache file.
var profileMu sync.Mutex

const profileMaxAge = 24 * time.Hour

type accountProfile struct {
	Email  string    `json:"email,omitempty"`
	Plan   string    `json:"plan,omitempty"`
	Status string    `json:"status,omitempty"`
	At     time.Time `json:"at"`
	Error  string    `json:"error,omitempty"`
}

func profilesPath(project string) string {
	return filepath.Join(filepath.Dir(settingsDir()), "data", "account-profiles.json")
}

func readProfiles(project string) map[string]accountProfile {
	profiles := map[string]accountProfile{}
	if data, err := os.ReadFile(profilesPath(project)); err == nil {
		_ = json.Unmarshal(data, &profiles)
	}
	return profiles
}

// Credential mtime moves on login and on the engine's token refresh. A failed ask is kept until that change, so a settings read does not retry a dead endpoint.
// The settings request ctx cancels an ask if the UI restarts.
func refreshProfiles(ctx context.Context, project string, urls profileURLs) {
	profileMu.Lock()
	defer profileMu.Unlock()
	profiles := readProfiles(project)
	dir := settingsDir()
	changed := false
	for _, provider := range []string{"claude", "xai"} {
		for _, key := range readAccountOrder(dir, provider, nil) {
			_, n, ok := accountNumberFromKey(provider, key)
			path := filepath.Join(dir, accountFileName(provider, n, ".json"))
			info, err := os.Stat(path)
			old := profiles[key]
			if !ok || err != nil || old.At.After(info.ModTime()) && (old.Error != "" || time.Since(old.At) < profileMaxAge) {
				continue
			}
			if ctx.Err() != nil {
				break
			}
			if auth, err := codex.LoadAuth(path); err == nil && auth.IsAPIKey() {
				continue
			}
			profiles[key] = askProfile(ctx, provider, path, urls, old)
			changed = true
		}
	}
	if !changed {
		return
	}
	// A failed cache write leaves the old file whole; the next read asks again.
	data, _ := json.Marshal(profiles)
	temp := profilesPath(project) + ".tmp"
	if os.MkdirAll(filepath.Dir(temp), 0o700) != nil || os.WriteFile(temp, data, 0o600) != nil || os.Rename(temp, profilesPath(project)) != nil {
		_ = os.Remove(temp)
	}
}

func askProfile(ctx context.Context, provider, path string, urls profileURLs, old accountProfile) accountProfile {
	language := lang.Current()
	old.At, old.Error = time.Now(), lang.Text(language, "조회 실패")
	var auth struct {
		Access string `json:"access_token"`
		Agent  string `json:"user_agent"`
	}
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &auth) != nil {
		return old
	}
	req, err := http.NewRequestWithContext(ctx, "GET", map[string]string{"claude": urls.claude, "xai": urls.xai}[provider], nil)
	if err != nil {
		return old
	}
	req.Header.Set("Authorization", "Bearer "+auth.Access)
	if provider == "claude" {
		req.Header.Set("anthropic-beta", "oauth-2025-04-20")
		req.Header.Set("User-Agent", auth.Agent)
	}
	resp, err := profileClient.Do(req)
	if err != nil {
		return old
	}
	defer resp.Body.Close()
	// Claude nests account/organization; xAI is flat, so one struct covers both.
	var body struct {
		Email   string `json:"email"`
		Tier    string `json:"subscriptionTier"`
		Account struct {
			Email string `json:"email"`
		} `json:"account"`
		Org struct {
			Type   string `json:"organization_type"`
			Tier   string `json:"rate_limit_tier"`
			Status string `json:"subscription_status"`
		} `json:"organization"`
	}
	if resp.StatusCode != 200 || json.NewDecoder(resp.Body).Decode(&body) != nil {
		old.Error = fmt.Sprintf(lang.Text(language, "조회 실패 HTTP %d"), resp.StatusCode)
		return old
	}
	if provider == "xai" {
		return accountProfile{Email: body.Email, Plan: body.Tier, At: old.At}
	}
	plan := strings.TrimPrefix(body.Org.Tier, "default_claude_")
	if plan == body.Org.Tier {
		plan = strings.TrimPrefix(body.Org.Type, "claude_")
	}
	return accountProfile{Email: body.Account.Email, Plan: planWords(plan), Status: body.Org.Status, At: old.At}
}

func planWords(slug string) string {
	words := strings.Fields(strings.ReplaceAll(slug, "_", " "))
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}
