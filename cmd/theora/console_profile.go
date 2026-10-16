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
)

// §17.40: Claude and xAI do not put the email or plan in their tokens, so the console asks each
// provider's profile endpoint once per credential change and keeps the answer in .theora/data.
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
	Start  string    `json:"start,omitempty"`
	At     time.Time `json:"at"`
	Error  string    `json:"error,omitempty"`
}

func profilesPath(project string) string {
	return filepath.Join(project, ".theora", "data", "account-profiles.json")
}

func readProfiles(project string) map[string]accountProfile {
	profiles := map[string]accountProfile{}
	if data, err := os.ReadFile(profilesPath(project)); err == nil {
		_ = json.Unmarshal(data, &profiles)
	}
	return profiles
}

// refreshProfiles asks again only when the credential file is newer than the last answer
// (login, or the engine's token refresh) or a good answer is a day old. A failed ask keeps the old
// fields and waits for the next credential change, so a settings read never retries a dead endpoint.
// ctx is the settings request's, so a UI restart cancels an ask in flight.
func refreshProfiles(ctx context.Context, project string, urls profileURLs) {
	profileMu.Lock()
	defer profileMu.Unlock()
	profiles := readProfiles(project)
	dir := filepath.Join(project, ".theora", "config")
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
	// The cache is only a cache: a failed write leaves the old file whole and the next read asks again.
	data, _ := json.Marshal(profiles)
	temp := profilesPath(project) + ".tmp"
	if os.MkdirAll(filepath.Dir(temp), 0o700) != nil || os.WriteFile(temp, data, 0o600) != nil || os.Rename(temp, profilesPath(project)) != nil {
		_ = os.Remove(temp)
	}
}

func askProfile(ctx context.Context, provider, path string, urls profileURLs, old accountProfile) accountProfile {
	old.At, old.Error = time.Now(), "조회 실패"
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
	// One shape for both answers: Claude nests account/organization, xAI is flat.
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
			Start  string `json:"subscription_created_at"`
		} `json:"organization"`
	}
	if resp.StatusCode != 200 || json.NewDecoder(resp.Body).Decode(&body) != nil {
		old.Error = fmt.Sprintf("조회 실패 HTTP %d", resp.StatusCode)
		return old
	}
	if provider == "xai" {
		return accountProfile{Email: body.Email, Plan: body.Tier, At: old.At}
	}
	plan := strings.TrimPrefix(body.Org.Tier, "default_claude_")
	if plan == body.Org.Tier {
		plan = strings.TrimPrefix(body.Org.Type, "claude_")
	}
	return accountProfile{Email: body.Account.Email, Plan: planWords(plan), Status: body.Org.Status, Start: body.Org.Start, At: old.At}
}

// planWords turns provider plan slugs into words: "max_5x" → "Max 5x", "pro" → "Pro".
func planWords(slug string) string {
	words := strings.Fields(strings.ReplaceAll(slug, "_", " "))
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}

// ponytail: Claude gives only the subscription start, so the end is the next monthly anniversary
// (user decision 2026-10-10; a 31st start ends on the month's last day). Yearly plans would need the provider's date.
func monthlyRenewal(start string, now time.Time) string {
	t, err := time.Parse(time.RFC3339Nano, start)
	if err != nil {
		return ""
	}
	for i := 1; i <= 1200; i++ {
		y, m, _ := t.Date()
		last := time.Date(y, m+time.Month(i)+1, 0, 0, 0, 0, 0, t.Location()).Day()
		next := time.Date(y, m+time.Month(i), min(t.Day(), last), t.Hour(), t.Minute(), t.Second(), 0, t.Location())
		if next.After(now) {
			return next.UTC().Format(time.RFC3339)
		}
	}
	return ""
}
