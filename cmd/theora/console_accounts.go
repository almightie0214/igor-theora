package main

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

// Public metadata only: do not construct a client or refresh credentials.
func consoleAccount(project, provider, key string, rank int, state accountState) consoleRow {
	language := lang.Current()
	row := consoleRow{"provider": provider, "key": key, "rank": rank, "name": key, "connected": false, "account_id": "", "expires_at": nil, "plan": "", "subscription_status": "", "subscription_until": "", "state": state.State, "until": state.Until, "reason": state.Reason, "error": ""}
	_, n, ok := accountNumberFromKey(provider, key)
	if !ok {
		return row
	}
	data, err := fileio.ReadFile(filepath.Join(settingsDir(), accountFileName(provider, n, ".json")))
	if os.IsNotExist(err) {
		return row
	}
	if err != nil {
		row["error"] = lang.Text(language, "자격 파일을 읽을 수 없음")
		return row
	}
	row["connected"] = true
	var fields struct {
		Account string    `json:"account_id"`
		Email   string    `json:"email"`
		IDToken string    `json:"id_token"`
		Expires time.Time `json:"expires_at"`
		APIKey  string    `json:"api_key"`
	}
	if json.Unmarshal(data, &fields) != nil {
		row["error"] = lang.Text(language, "자격 파일 형식 오류")
		return row
	}
	auth := &codex.Auth{Provider: provider, APIKey: fields.APIKey, Email: fields.Email, AccountID: fields.Account}
	portal := portalSessionExists(settingsDir(), provider, key)
	row["tracked"] = providerOptions(provider, auth).QuotaURL != "" || portal
	if auth.IsAPIKey() {
		if _, ok := portalSessionPath(settingsDir(), provider, key); ok {
			row["portal"] = portal
		}
		row["kind"], row["name"], row["plan"] = "api_key", auth.DisplayName(key), lang.Text(language, "API 크레딧")
		return row
	}
	if fields.Email == "" && (provider == "codex" || provider == "xai") {
		fields.Email, _ = codex.EmailFromJWT(fields.IDToken)
	}
	profile := readProfiles(project)[key]
	if fields.Email == "" {
		fields.Email = profile.Email
	}
	name := fields.Email
	if name == "" {
		name = fields.Account
	}
	if name == "" {
		name = key
	}
	row["name"], row["account_id"], row["expires_at"] = name, fields.Account, fields.Expires
	if provider == "codex" {
		row["subscription_until"], row["plan"] = consoleSubscription(fields.IDToken)
	} else {
		row["plan"], row["subscription_status"] = profile.Plan, profile.Status
	}
	return row
}

func consoleSubscription(token string) (string, string) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return "", ""
	}
	data, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", ""
	}
	var claims struct {
		Auth struct {
			Until string `json:"chatgpt_subscription_active_until"`
			Plan  string `json:"chatgpt_plan_type"`
		} `json:"https://api.openai.com/auth"`
	}
	if json.Unmarshal(data, &claims) != nil {
		return "", ""
	}
	return claims.Auth.Until, planWords(claims.Auth.Plan)
}

func consoleAccountStates(project string) map[string]accountState {
	var state accountsState
	root, err := engineRoot()
	if err != nil {
		return nil
	}
	data, err := fileio.ReadFile(filepath.Join(root, ".theora", "data", "accounts.state"))
	if err == nil {
		_ = json.Unmarshal(data, &state)
	}
	return state.Accounts
}

func consoleAccounts(project string) []consoleRow {
	rows := []consoleRow{}
	states := consoleAccountStates(project)
	dir := settingsDir()
	for _, provider := range accountProviders {
		for i, key := range readAccountOrder(dir, provider, nil) {
			rows = append(rows, consoleAccount(project, provider, key, i+1, states[key]))
		}
	}
	return rows
}
