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
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

// Public account details come from provider profiles, not stale token claims.
type profileURLs struct{ claude, xai, codex string }

var accountProfileURLs = profileURLs{
	claude: "https://api.anthropic.com/api/oauth/profile",
	xai:    "https://cli-chat-proxy.grok.com/v1/user?include=subscription",
	codex:  "https://chatgpt.com/backend-api/subscriptions",
}

var profileClient = &http.Client{Timeout: 10 * time.Second}

// One refresh at a time: concurrent settings reads would ask twice and race on the cache file.
var profileMu sync.Mutex

const profileMaxAge = 24 * time.Hour

type accountProfile struct {
	Email  string    `json:"email,omitempty"`
	Plan   string    `json:"plan,omitempty"`
	Status string    `json:"status,omitempty"`
	Until  time.Time `json:"until,omitzero"`
	At     time.Time `json:"at"`
	Error  string    `json:"error,omitempty"`
}

func profilesPath(project string) string {
	return filepath.Join(filepath.Dir(settingsDir()), "data", "account-profiles.json")
}

func readProfiles(project string) map[string]accountProfile {
	profiles := map[string]accountProfile{}
	if data, err := fileio.ReadFile(profilesPath(project)); err == nil {
		_ = json.Unmarshal(data, &profiles)
	}
	return profiles
}

// Credential mtime moves on login and on the engine's token refresh.
// Codex expiry is rechecked once after it passes, then follows the daily cache.
// The settings request ctx cancels an ask if the UI restarts.
func refreshProfiles(ctx context.Context, project string, urls profileURLs) {
	profileMu.Lock()
	defer profileMu.Unlock()
	profiles := readProfiles(project)
	dir := settingsDir()
	changed := false
	for _, provider := range []string{"claude", "xai", "codex"} {
		for _, key := range readAccountOrder(dir, provider, nil) {
			_, n, ok := accountNumberFromKey(provider, key)
			path := filepath.Join(dir, accountFileName(provider, n, ".json"))
			info, err := os.Stat(path)
			old := profiles[key]
			if !ok || err != nil {
				continue
			}
			if old.current(provider, info.ModTime(), time.Now()) {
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
	path := profilesPath(project)
	_ = writeConfigJSON(filepath.Dir(path), filepath.Base(path), profiles)
}

func (p accountProfile) current(provider string, modified, now time.Time) bool {
	if !p.At.After(modified) {
		return false
	}
	if provider != "codex" && p.Error != "" {
		return true
	}
	return now.Sub(p.At) < profileMaxAge && !(p.At.Before(p.Until) && !p.Until.After(now))
}

func askProfile(ctx context.Context, provider, path string, urls profileURLs, old accountProfile) accountProfile {
	language := lang.Current()
	if provider == "codex" {
		old = accountProfile{}
	}
	old.At, old.Error = time.Now(), lang.Text(language, "조회 실패")
	var auth struct {
		Access string `json:"access_token"`
		Agent  string `json:"user_agent"`
		ID     string `json:"account_id"`
	}
	data, err := fileio.ReadFile(path)
	if err != nil || json.Unmarshal(data, &auth) != nil {
		return old
	}
	req, err := http.NewRequestWithContext(ctx, "GET", map[string]string{"claude": urls.claude, "xai": urls.xai, "codex": urls.codex}[provider], nil)
	if err != nil {
		return old
	}
	req.Header.Set("Authorization", "Bearer "+auth.Access)
	if provider == "claude" {
		req.Header.Set("anthropic-beta", "oauth-2025-04-20")
	}
	if provider == "claude" || provider == "codex" {
		req.Header.Set("User-Agent", auth.Agent)
	}
	if provider == "codex" {
		query := req.URL.Query()
		query.Set("account_id", auth.ID)
		req.URL.RawQuery = query.Encode()
		req.Header.Set("ChatGPT-Account-Id", auth.ID)
	}
	resp, err := profileClient.Do(req)
	if err != nil {
		return old
	}
	defer resp.Body.Close()
	// Claude nests account/organization; xAI and Codex are flat.
	var body struct {
		Email   string    `json:"email"`
		Tier    string    `json:"subscriptionTier"`
		Plan    string    `json:"plan_type"`
		Until   time.Time `json:"active_until"`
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
	if provider == "codex" {
		return accountProfile{Plan: planWords(body.Plan), Until: body.Until, At: old.At}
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
