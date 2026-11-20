package main

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

func consoleOrderWriteRoutes() []consoleRoute {
	return []consoleRoute{consolePostRoute("/provider/credits", false, false, consoleRouteBody{media: "application/json", limit: 64 * 1024}, func(c *consoleControl, _ context.Context, _ string, data []byte, target consoleTarget) (consoleRow, int, error) {
		return c.credits(data, target)
	})}
}

// A missing or invalid credits.json is absence, so every account is false (§8.5).
func consoleCredits(dir string, accounts []consoleRow) map[string]bool {
	saved := map[string]bool{}
	data, err := fileio.ReadFile(filepath.Join(dir, "credits.json"))
	if err != nil || json.Unmarshal(data, &saved) != nil {
		saved = map[string]bool{}
	}
	allow := map[string]bool{}
	for _, account := range accounts {
		if account["kind"] != "api_key" {
			key := account["key"].(string)
			allow[key] = saved[key]
		}
	}
	return allow
}

// The file is written even when the engine is down; wake only asks it to reread.
func (c *consoleControl) credits(data []byte, target consoleTarget) (consoleRow, int, error) {
	var input struct {
		Account string `json:"account"`
		Allow   *bool  `json:"allow"`
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	if input.Account == "" || input.Allow == nil {
		return nil, 400, errors.New("account and allow bool are required")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	dir := secretsDir()
	allow := consoleCredits(dir, consoleAccounts(c.home))
	previous, found := allow[input.Account]
	if !found {
		return nil, 400, errors.New("account must be a current subscription account")
	}
	allow[input.Account] = *input.Allow
	if err := writeConfigJSON(dir, "credits.json", allow); err != nil {
		return nil, 500, err
	}
	c.wakeEngine(c.home, target.Wake)
	if previous != *input.Allow {
		c.signals.change(c.home, []string{"login"})
	}
	return consoleRow{"credits": allow}, 200, nil
}

func containsAccount(keys []string, key string) bool {
	for _, item := range keys {
		if item == key {
			return true
		}
	}
	return false
}

func (c *consoleControl) disconnect(data []byte, target consoleTarget) (consoleRow, int, error) {
	language := lang.Current()
	var input struct {
		Provider string `json:"provider"`
		Account  string `json:"account"`
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	if !c.accountProvider(input.Provider) || input.Account == "" {
		return nil, 400, errors.New("provider and account are required")
	}
	if _, _, ok := accountNumberFromKey(input.Provider, input.Account); !ok {
		return nil, 400, errInvalidAccount
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.login {
		return nil, 409, errors.New(lang.Text(language, "로그인이 진행 중이다"))
	}
	var err error
	if input.Provider == "agy" {
		if err = c.agy.disconnect(c.ctx, input.Account); err != nil {
			return nil, 409, errors.New(lang.Text(language, err.Error()))
		}
		err = removeAccountOrder(secretsDir(), input.Provider, input.Account)
	} else {
		err = logoutAccount(c.home, input.Provider, input.Account)
	}
	if errors.Is(err, errPortalBusy) {
		return nil, 409, err
	}
	if errors.Is(err, errInvalidAccount) {
		return nil, 400, err
	}
	if err != nil {
		return nil, 500, err
	}
	c.signals.change(c.home, []string{"login"}) // login is the snapshot signal: providers carry connected.
	c.wakeEngine(c.home, target.Wake)
	return consoleRow{}, 200, nil
}

func (c *consoleControl) accountProvider(provider string) bool {
	return loginProviderName(provider) || provider == "agy" && c.agy != nil
}

func (c *consoleControl) order(data []byte, target consoleTarget) (consoleRow, int, error) {
	return c.orderWith(data, target, writeOrderDoc)
}

func (c *consoleControl) orderWith(data []byte, target consoleTarget, write func(string, accountOrderDoc) error) (consoleRow, int, error) {
	var input struct {
		Provider string   `json:"provider"`
		Accounts []string `json:"accounts"`
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	if !c.accountProvider(input.Provider) || input.Accounts == nil {
		return nil, 400, errors.New("provider and accounts are required")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.login {
		return nil, 409, errors.New(lang.Text(lang.Current(), "로그인이 진행 중이다"))
	}
	dir := secretsDir()
	keys := accountFiles(dir, input.Provider)
	if !accountPermutation(keys, input.Accounts) {
		return nil, 400, errors.New("accounts must contain each current provider key exactly once")
	}
	doc, err := loadOrderDoc(dir)
	if err != nil {
		return nil, 500, err
	}
	previous := orderAccounts(keys, doc, input.Provider)
	doc[input.Provider] = input.Accounts
	if err := write(dir, doc); err != nil {
		return nil, 500, err
	}
	c.wakeEngine(c.home, target.Wake)
	if !slices.Equal(previous, input.Accounts) {
		c.signals.change(c.home, []string{"login"})
	}
	return consoleRow{}, 200, nil
}

func accountPermutation(keys, ordered []string) bool {
	if len(keys) != len(ordered) {
		return false
	}
	seen := make(map[string]bool, len(ordered))
	for _, key := range ordered {
		if seen[key] || !containsAccount(keys, key) {
			return false
		}
		seen[key] = true
	}
	return true
}
