package main

import (
	"errors"
	"path/filepath"
)

func containsAccount(keys []string, key string) bool {
	for _, item := range keys {
		if item == key {
			return true
		}
	}
	return false
}

func (c *consoleControl) disconnect(data []byte) (consoleRow, int, error) {
	var input struct {
		Provider string `json:"provider"`
		Account  string `json:"account"`
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	if !loginProviderName(input.Provider) || input.Account == "" {
		return nil, 400, errors.New("provider and account are required")
	}
	if _, _, ok := accountNumberFromKey(input.Provider, input.Account); !ok {
		return nil, 400, errInvalidAccount
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.login {
		return nil, 409, errors.New("로그인이 진행 중이다")
	}
	err := logoutAccount(c.project, input.Provider, input.Account)
	if errors.Is(err, errInvalidAccount) {
		return nil, 400, err
	}
	if err != nil {
		return nil, 500, err
	}
	connectWake(c.wake)
	return consoleRow{}, 200, nil
}

func (c *consoleControl) order(data []byte) (consoleRow, int, error) {
	var input struct {
		Provider string   `json:"provider"`
		Accounts []string `json:"accounts"`
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	if !loginProviderName(input.Provider) || input.Accounts == nil {
		return nil, 400, errors.New("provider and accounts are required")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	dir := filepath.Join(c.project, ".theora", "config")
	keys := accountFiles(dir, input.Provider)
	if !accountPermutation(keys, input.Accounts) {
		return nil, 400, errors.New("accounts must contain each current provider key exactly once")
	}
	doc, err := loadOrderDoc(dir)
	if err != nil {
		return nil, 500, err
	}
	doc[input.Provider] = input.Accounts
	if err := writeOrderDoc(dir, doc); err != nil {
		return nil, 500, err
	}
	connectWake(c.wake)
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
