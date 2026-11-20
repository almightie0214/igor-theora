package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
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
	if provider == "agy" {
		return consoleAgyAccount(row, key, state)
	}
	auth, err := codex.LoadAuth(filepath.Join(secretsDir(), accountFileName(provider, n, ".json")))
	if errors.Is(err, codex.ErrNotLoggedIn) {
		return row
	}
	if err != nil {
		row["error"] = lang.Text(language, "자격 파일을 읽을 수 없음")
		if errors.Is(err, codex.ErrAuthFileInvalid) {
			row["error"] = lang.Text(language, "자격 파일 형식 오류")
		}
		return row
	}
	row["connected"] = true
	portal := portalSessionExists(secretsDir(), provider, key)
	row["tracked"] = providerOptions(provider, auth).QuotaURL != "" || portal
	if auth.IsAPIKey() {
		if _, ok := portalSessionPath(secretsDir(), provider, key); ok {
			row["portal"] = portal
		}
		row["kind"], row["name"] = "api_key", auth.DisplayName(key)
		return row
	}
	profile := readProfiles(project)[key]
	if auth.Email == "" {
		auth.Email = profile.Email
	}
	name := auth.Email
	if name == "" {
		name = auth.AccountID
	}
	if name == "" {
		name = key
	}
	row["name"], row["account_id"], row["expires_at"] = name, auth.AccountID, auth.ExpiresAt
	row["plan"], row["subscription_status"] = profile.Plan, profile.Status
	if !profile.Until.IsZero() {
		row["subscription_until"] = profile.Until.Format(time.RFC3339)
	}
	return row
}

func consoleAgyAccount(row consoleRow, key string, state accountState) consoleRow {
	row["reason"] = localizeAgyText(lang.Current(), state.Reason)
	slot := newAgySlot(secretsDir())
	account, err := slot.account(key)
	if err != nil {
		row["error"] = localizeAgyText(lang.Current(), errSlotIO.Error())
		return row
	}
	row["name"], row["connected"], row["tracked"] = account.Email, true, true
	snapshot, err := slot.snapshot()
	row["active"] = err == nil && snapshot.Active == key
	if state.State == "rejected" && state.AuthRevision != agyDigest(account.Credential) {
		row["state"], row["reason"], row["until"] = "", "", ""
	}
	return row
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

// A failed refresh observation must not hide independently readable settings.
func consoleAgyRefreshError() string {
	root, err := engineRoot()
	if err != nil {
		return localizeAgyText(lang.Current(), errSlotIO.Error())
	}
	state, err := readAccountState(filepath.Join(root, ".theora", "data", "accounts.state"))
	if errors.Is(err, os.ErrNotExist) {
		return ""
	}
	if err != nil {
		return localizeAgyText(lang.Current(), errSlotIO.Error())
	}
	return localizeAgyText(lang.Current(), state.AgyRefreshError)
}

func consoleAccounts(project string) []consoleRow {
	rows := []consoleRow{}
	states := consoleAccountStates(project)
	dir := secretsDir()
	for _, provider := range append(append([]string{}, accountProviders...), "agy") {
		for i, key := range readAccountOrder(dir, provider, nil) {
			rows = append(rows, consoleAccount(project, provider, key, i+1, states[key]))
		}
	}
	return rows
}
